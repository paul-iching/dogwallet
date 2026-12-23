package btc

import (
	"bytes"
	"encoding/hex"
	"errors"

	"dogwallet/internal/bitcoin"

	"github.com/btcsuite/btcd/btcutil"
	"github.com/btcsuite/btcd/chaincfg"
	"github.com/btcsuite/btcd/chaincfg/chainhash"
	"github.com/btcsuite/btcd/txscript"
	"github.com/btcsuite/btcd/wire"
)

const maxSats = int64(21_000_000 * 100_000_000)

type UTXO struct {
	TxID      string `json:"txid"`
	Vout      uint32 `json:"vout"`
	ValueSats int64  `json:"value_sats"`
}

type PrevUTXO struct {
	TxID      string `json:"txid"`
	Vout      uint32 `json:"vout"`
	ValueSats int64  `json:"value_sats"`
}

type CoinSelectionResult struct {
	Selected   []UTXO
	TotalInput int64
	FeeSats    int64
	ChangeSats int64
}

type RBFReplaceResult struct {
	NewTxID    string
	RawTxHex   string
	NewFeeSats int64
}

func estimateP2WPKHVBytes(numIn, numOut int) int64 {
	stripped := 8 + wire.VarIntSerializeSize(uint64(numIn)) + wire.VarIntSerializeSize(uint64(numOut)) + numIn*41 + numOut*31
	return int64((stripped*4 + 2 + numIn*109 + 3) / 4)
}

func SelectCoinsBnB(utxos []UTXO, targetSats int64, feeRateSatVB int64) (*CoinSelectionResult, error) {
	return selectCoins(utxos, targetSats, feeRateSatVB, estimateP2WPKHVBytes)
}

func BuildAndSignP2WPKH(wifStr, toAddrStr, changeAddrStr string, amountSats int64, sel *CoinSelectionResult) (string, error) {
	return BuildAndSign(bitcoin.Native, wifStr, toAddrStr, changeAddrStr, amountSats, sel)
}

func BuildAndSign(format bitcoin.Format, wifStr, toAddrStr, changeAddrStr string, amountSats int64, sel *CoinSelectionResult) (string, error) {
	if sel == nil || amountSats < minOutputSats || len(sel.Selected) == 0 || len(sel.Selected) > int(maxStandardVBytes/57) {
		return "", errors.New("无效交易金额或选币结果")
	}
	wif, err := btcutil.DecodeWIF(wifStr)
	if err != nil {
		return "", err
	}
	defer wif.PrivKey.Zero()

	if amountSats > maxSats || sel.FeeSats <= 0 || sel.ChangeSats < 0 || (sel.ChangeSats > 0 && sel.ChangeSats < minOutputSats) {
		return "", errors.New("转账金额、费用或找零无效")
	}
	self, err := bitcoin.Address(wif, format)
	if err != nil || self.EncodeAddress() != changeAddrStr {
		return "", errors.New("找零地址不属于签名账户")
	}
	selfPkScript, err := txscript.PayToAddrScript(self)
	if err != nil {
		return "", err
	}
	var sum int64
	seen := make(map[wire.OutPoint]bool)
	toScript, err := outputScript(toAddrStr)
	if err != nil {
		return "", err
	}

	tx := wire.NewMsgTx(2)
	prevFetcher := txscript.NewMultiPrevOutFetcher(nil)

	for _, u := range sel.Selected {
		h, err := chainhash.NewHashFromStr(u.TxID)
		if err != nil || len(u.TxID) != 64 || u.ValueSats <= 0 || u.ValueSats > maxSats-sum {
			return "", errors.New("无效的 BTC 输入")
		}
		sum += u.ValueSats
		op := wire.OutPoint{Hash: *h, Index: u.Vout}
		if seen[op] {
			return "", errors.New("重复的 BTC 输入")
		}
		seen[op] = true
		txIn := wire.NewTxIn(&op, nil, nil)
		txIn.Sequence = 0xfffffffd // 启用 BIP-125 RBF
		tx.AddTxIn(txIn)

		prevFetcher.AddPrevOut(op, wire.NewTxOut(u.ValueSats, selfPkScript))
	}

	if sum != sel.TotalInput || sum < amountSats || sel.FeeSats > sum-amountSats || sum-amountSats-sel.FeeSats != sel.ChangeSats {
		return "", errors.New("输入总额与转账、费用、找零不匹配")
	}
	tx.AddTxOut(wire.NewTxOut(amountSats, toScript))
	if sel.ChangeSats >= minOutputSats {
		tx.AddTxOut(wire.NewTxOut(sel.ChangeSats, selfPkScript))
	}

	sigHashes := txscript.NewTxSigHashes(tx, prevFetcher)
	for i := range tx.TxIn {
		outPoint := tx.TxIn[i].PreviousOutPoint
		prevOut := prevFetcher.FetchPrevOutput(outPoint)
		if err := signInput(format, wif, tx, sigHashes, i, prevOut); err != nil {
			return "", err
		}
		engine, err := txscript.NewEngine(prevOut.PkScript, tx, i, txscript.StandardVerifyFlags, nil, sigHashes, prevOut.Value, prevFetcher)
		if err != nil {
			return "", err
		}
		if err = engine.Execute(); err != nil {
			return "", err
		}
	}

	if int64(tx.SerializeSizeStripped()*3+tx.SerializeSize()) > maxStandardVBytes*4 {
		return "", errors.New("交易大小超过标准中继限制")
	}
	var buf bytes.Buffer
	if err := tx.Serialize(&buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf.Bytes()), nil
}

func SpeedUpP2WPKH(wifStr, origRawTxHex string, prevInputs, extraUTXOs []PrevUTXO, changeAddrStr string, targetFeeRate int64, params *chaincfg.Params) (*RBFReplaceResult, error) {
	return replaceP2WPKH(wifStr, origRawTxHex, prevInputs, extraUTXOs, changeAddrStr, targetFeeRate, params, false)
}

func CancelP2WPKH(wifStr, origRawTxHex string, prevInputs, extraUTXOs []PrevUTXO, selfAddrStr string, targetFeeRate int64, params *chaincfg.Params) (*RBFReplaceResult, error) {
	return replaceP2WPKH(wifStr, origRawTxHex, prevInputs, nil, selfAddrStr, targetFeeRate, params, true)
}

// Only replace a wallet-generated transaction with a verified signature for
// every original input. Never use a caller-provided refund address as proof.
func replaceP2WPKH(wifStr, rawHex string, inputs, extra []PrevUTXO, self string, rate int64, params *chaincfg.Params, cancel bool) (*RBFReplaceResult, error) {
	if params == nil {
		params = &chaincfg.MainNetParams
	}
	if params.Net != chaincfg.MainNetParams.Net || rate <= 0 || len(inputs) == 0 || len(rawHex) > 8000000 {
		return nil, errors.New("替换交易网络、输入或费率无效")
	}
	key, err := btcutil.DecodeWIF(wifStr)
	if err != nil {
		return nil, err
	}
	defer key.PrivKey.Zero()
	addr, err := btcutil.NewAddressWitnessPubKeyHash(btcutil.Hash160(key.SerializePubKey()), params)
	if err != nil || !key.IsForNet(params) || !key.CompressPubKey || addr.EncodeAddress() != self {
		return nil, errors.New("退款地址与签名账户不符")
	}
	script, err := txscript.PayToAddrScript(addr)
	if err != nil {
		return nil, err
	}
	raw, err := hex.DecodeString(rawHex)
	if err != nil {
		return nil, err
	}
	reader := bytes.NewReader(raw)
	tx := wire.NewMsgTx(2)
	if tx.Deserialize(reader) != nil || reader.Len() != 0 || tx.Version != 2 || tx.LockTime != 0 || len(tx.TxIn) != len(inputs) || len(tx.TxOut) < 1 || len(tx.TxOut) > 2 {
		return nil, errors.New("原交易结构无效")
	}
	sel := &CoinSelectionResult{}
	fetcher := txscript.NewMultiPrevOutFetcher(nil)
	for i, in := range inputs {
		op := tx.TxIn[i].PreviousOutPoint
		if op.Hash.String() != in.TxID || op.Index != in.Vout || tx.TxIn[i].Sequence != 0xfffffffd || fetcher.FetchPrevOutput(op) != nil || in.ValueSats <= 0 || in.ValueSats > maxSats-sel.TotalInput {
			return nil, errors.New("原交易输入不匹配")
		}
		sel.TotalInput += in.ValueSats
		sel.Selected = append(sel.Selected, UTXO(in))
		fetcher.AddPrevOut(op, wire.NewTxOut(in.ValueSats, script))
	}
	hashes := txscript.NewTxSigHashes(tx, fetcher)
	for i, in := range inputs {
		wit := tx.TxIn[i].Witness
		if len(wit) != 2 || len(wit[0]) == 0 || wit[0][len(wit[0])-1] != byte(txscript.SigHashAll) {
			return nil, errors.New("原交易未签署全部输出")
		}
		engine, e := txscript.NewEngine(script, tx, i, txscript.StandardVerifyFlags, nil, hashes, in.ValueSats, fetcher)
		if e != nil || engine.Execute() != nil {
			return nil, errors.New("原交易签名校验失败")
		}
	}
	oldFee := sel.TotalInput
	for i, out := range tx.TxOut {
		if out.Value <= 0 || out.Value > oldFee || i == 1 && !bytes.Equal(script, out.PkScript) {
			return nil, errors.New("原交易金额或找零无效")
		}
		oldFee -= out.Value
	}
	to, amount, outputs := self, int64(0), 1
	if !cancel {
		_, addrs, n, e := txscript.ExtractPkScriptAddrs(tx.TxOut[0].PkScript, params)
		if e != nil || len(addrs) != 1 || n != 1 {
			return nil, errors.New("不支持该收款脚本")
		}
		canonical, e := txscript.PayToAddrScript(addrs[0])
		if e != nil || !bytes.Equal(canonical, tx.TxOut[0].PkScript) {
			return nil, errors.New("无法保留原收款脚本")
		}
		to, amount, outputs = addrs[0].EncodeAddress(), tx.TxOut[0].Value, 2
	}
	destination, err := outputScript(to)
	if err != nil {
		return nil, err
	}
	estimate, err := feeEstimator(script, destination)
	if err != nil {
		return nil, err
	}
	for {
		size := estimate(len(sel.Selected), outputs)
		if size > maxStandardVBytes {
			return nil, errors.New("替换交易超过标准大小限制")
		}
		if rate > maxSats/size {
			return nil, errors.New("无效的替换费率")
		}
		sel.FeeSats = size * rate
		remaining := sel.TotalInput - amount - sel.FeeSats
		if remaining >= 546 || !cancel && remaining == 0 {
			if cancel {
				amount = remaining
			} else {
				sel.ChangeSats = remaining
			}
			break
		}
		if len(extra) == 0 {
			return nil, errors.New("余额不足或找零过小")
		}
		in := extra[0]
		extra = extra[1:]
		if in.ValueSats <= 0 || in.ValueSats > maxSats-sel.TotalInput {
			return nil, errors.New("额外输入金额无效")
		}
		sel.Selected = append(sel.Selected, UTXO(in))
		sel.TotalInput += in.ValueSats
	}
	if sel.FeeSats <= oldFee {
		return nil, errors.New("替换费用未提高")
	}
	signed, err := BuildAndSignP2WPKH(wifStr, to, self, amount, sel)
	if err != nil {
		return nil, err
	}
	id, err := TransactionID(signed)
	if err != nil {
		return nil, err
	}
	return &RBFReplaceResult{NewTxID: id, RawTxHex: signed, NewFeeSats: sel.FeeSats}, nil
}

// TransactionID computes the canonical txid before sending any bytes to a node.
func TransactionID(rawHex string) (string, error) {
	if len(rawHex) > 2*int(maxStandardVBytes*4) {
		return "", errors.New("交易数据过大")
	}
	raw, err := hex.DecodeString(rawHex)
	if err != nil {
		return "", err
	}
	tx := wire.NewMsgTx(2)
	reader := bytes.NewReader(raw)
	if err := tx.Deserialize(reader); err != nil {
		return "", err
	}
	if reader.Len() != 0 || len(tx.TxIn) == 0 || len(tx.TxOut) == 0 {
		return "", errors.New("交易数据无效")
	}
	return tx.TxHash().String(), nil
}
