package btc

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"

	"dogwallet/internal/bitcoin"

	"github.com/btcsuite/btcd/btcutil"
	"github.com/btcsuite/btcd/chaincfg"
	"github.com/btcsuite/btcd/txscript"
	"github.com/btcsuite/btcd/wire"
)

func outputScript(addr string) ([]byte, error) {
	a, err := btcutil.DecodeAddress(addr, &chaincfg.MainNetParams)
	if err != nil || !a.IsForNet(&chaincfg.MainNetParams) {
		return nil, errors.New("需要有效的 Bitcoin 主网地址")
	}
	if _, raw := a.(*btcutil.AddressPubKey); raw {
		return nil, errors.New("不能使用原始公钥")
	}
	return txscript.PayToAddrScript(a)
}

// Input sizes round up for variable-length DER signatures. Output cost
// depends on the actual destination and change scripts.
func SelectCoinsForAddress(utxos []UTXO, amount, rate int64, from, to string) (*CoinSelectionResult, error) {
	source, err := outputScript(from)
	if err != nil {
		return nil, err
	}
	dest, err := outputScript(to)
	if err != nil {
		return nil, err
	}
	estimate, err := feeEstimator(source, dest)
	if err != nil {
		return nil, err
	}
	return selectCoins(utxos, amount, rate, estimate)
}

// Estimate full serialized weight, including marker/flag, CompactSize
// counts and each actual output script. Round up once at transaction level.
func feeEstimator(source, dest []byte) (func(int, int) int64, error) {
	var base, witness int
	switch {
	case txscript.IsPayToPubKeyHash(source):
		base = 149
	case txscript.IsPayToScriptHash(source):
		base, witness = 64, 109
	case txscript.IsPayToWitnessPubKeyHash(source):
		base, witness = 41, 109
	case txscript.IsPayToTaproot(source):
		base, witness = 41, 66
	default:
		return nil, errors.New("不支持此付款地址")
	}
	outputSize := func(script []byte) int { return 8 + wire.VarIntSerializeSize(uint64(len(script))) + len(script) }
	return func(inputs, outputs int) int64 {
		stripped := 8 + wire.VarIntSerializeSize(uint64(inputs)) + wire.VarIntSerializeSize(uint64(outputs)) + inputs*base + outputSize(dest)
		if outputs == 2 {
			stripped += outputSize(source)
		}
		weight := stripped * 4
		if witness > 0 {
			weight += 2 + inputs*witness
		}
		return int64((weight + 3) / 4)
	}, nil
}

func signInput(f bitcoin.Format, wif *btcutil.WIF, tx *wire.MsgTx, hashes *txscript.TxSigHashes, i int, prev *wire.TxOut) error {
	var err error
	in := tx.TxIn[i]
	switch f {
	case bitcoin.Legacy:
		in.SignatureScript, err = txscript.SignatureScript(tx, i, prev.PkScript, txscript.SigHashAll, wif.PrivKey, true)
	case bitcoin.Taproot:
		in.Witness, err = txscript.TaprootWitnessSignature(tx, hashes, i, prev.Value, prev.PkScript, txscript.SigHashDefault, wif.PrivKey)
	case bitcoin.Native, bitcoin.Nested:
		program := prev.PkScript
		if f == bitcoin.Nested {
			a, e := bitcoin.Address(wif, bitcoin.Native)
			if e != nil {
				return e
			}
			program, e = txscript.PayToAddrScript(a)
			if e != nil {
				return e
			}
			in.SignatureScript, e = txscript.NewScriptBuilder().AddData(program).Script()
			if e != nil {
				return e
			}
		}
		in.Witness, err = txscript.WitnessSignature(tx, hashes, i, prev.Value, program, txscript.SigHashAll, wif.PrivKey, true)
	default:
		return errors.New("不支持此签名类型")
	}
	return err
}

// Legacy signatures do not commit to input amounts. Bind each amount to
// its previous transaction before letting an API-supplied value set the fee.
func (c *MempoolClient) VerifyLegacyInputs(ctx context.Context, addr string, inputs []UTXO) error {
	script, err := outputScript(addr)
	if err != nil || !txscript.IsPayToPubKeyHash(script) {
		return errors.New("Legacy 付款地址无效")
	}
	inputs, err = validatedInputs(inputs)
	if err != nil {
		return err
	}
	if len(inputs) == 0 {
		return errors.New("缺少 Legacy 输入")
	}
	// Multiple selected outputs can reference a single previous transaction.
	// Group them and fetch each transaction only once.
	groups := make(map[string][]UTXO)
	var order []string
	for _, in := range inputs {
		if _, exists := groups[in.TxID]; !exists {
			order = append(order, in.TxID)
		}
		groups[in.TxID] = append(groups[in.TxID], in)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	jobs := make(chan string, len(order))
	for _, id := range order {
		jobs <- id
	}
	close(jobs)
	var workers sync.WaitGroup
	var firstErr error
	var once sync.Once
	for range min(4, len(order)) {
		workers.Go(func() {
			for id := range jobs {
				if ctx.Err() != nil {
					return
				}
				err := c.pool.Execute(c.poolKey, func(base string) error {
					if err := ctx.Err(); err != nil {
						return err
					}
					req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+"/tx/"+id+"/hex", nil)
					if err != nil {
						return err
					}
					resp, err := c.httpClient.Do(req)
					if err != nil {
						return err
					}
					defer resp.Body.Close()
					if resp.StatusCode != http.StatusOK {
						return errors.New("无法获取 Legacy 输入交易")
					}
					return verifyPreviousOutputs(resp.Body, script, id, groups[id])
				})
				if err != nil {
					once.Do(func() { firstErr = err; cancel() })
					return
				}
			}
		})
	}
	workers.Wait()
	if firstErr != nil {
		return firstErr
	}
	return ctx.Err()
}

func verifyPrevious(r io.Reader, script []byte, in UTXO) error {
	return verifyPreviousOutputs(r, script, in.TxID, []UTXO{in})
}

func verifyPreviousOutputs(r io.Reader, script []byte, txid string, inputs []UTXO) error {
	bad := errors.New("Legacy 输入交易校验失败")
	data, err := io.ReadAll(io.LimitReader(r, 8000001))
	if err != nil || len(data) > 8000000 {
		return bad
	}
	raw, err := hex.DecodeString(strings.TrimSpace(string(data)))
	if err != nil {
		return bad
	}
	reader := bytes.NewReader(raw)
	var prev wire.MsgTx
	if prev.Deserialize(reader) != nil || reader.Len() != 0 || prev.TxHash().String() != txid {
		return bad
	}
	for _, in := range inputs {
		if uint64(in.Vout) >= uint64(len(prev.TxOut)) || in.TxID != txid {
			return bad
		}
		out := prev.TxOut[in.Vout]
		if out.Value != in.ValueSats || !bytes.Equal(out.PkScript, script) {
			return bad
		}
	}
	return nil
}
