package income

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"

	"dogwallet/internal/infra"
)

// ScanBitcoinActivity reads only the selected address's recent confirmed
// transactions. For chain-discovered transactions report the address's net
// debit or credit; that avoids counting change as extra income.
func ScanBitcoinActivity(ctx context.Context, pool *infra.RPCPool, accountID, address string) ([]infra.TransactionRecord, error) {
	var rows []infra.TransactionRecord
	err := pool.Execute("btc_mempool_api", func(base string) error {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+"/address/"+url.PathEscape(address)+"/txs/chain", nil)
		if err != nil {
			return err
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("BTC HTTP %d", resp.StatusCode)
		}
		rows, err = decodeBitcoinActivity(resp.Body, accountID, address)
		return err
	})
	if err != nil {
		return nil, err
	}
	return rows, nil
}

const bitcoinMaxSats int64 = 21_000_000 * 100_000_000

type bitcoinOutput struct {
	Address string `json:"scriptpubkey_address"`
	Value   *int64 `json:"value"`
}

func decodeBitcoinActivity(r io.Reader, accountID, address string) ([]infra.TransactionRecord, error) {
	const limit = 16 << 20
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if len(data) > limit {
		return nil, bad
	}
	var txs []struct {
		Txid string
		Vin  []struct {
			Prevout    *bitcoinOutput
			IsCoinbase bool `json:"is_coinbase"`
		}
		Vout   []bitcoinOutput
		Status struct {
			Confirmed bool
			Time      int64 `json:"block_time"`
		}
	}
	if err := json.Unmarshal(data, &txs); err != nil {
		return nil, err
	}
	if txs == nil {
		return nil, bad
	}
	var rows []infra.TransactionRecord
	seen := map[string]bool{}
	for _, tx := range txs {
		if !tx.Status.Confirmed {
			continue
		}
		if tx.Status.Time <= 0 || len(tx.Vin) == 0 || len(tx.Vout) == 0 {
			return nil, bad
		}
		if b, e := hex.DecodeString(tx.Txid); e != nil || len(b) != 32 {
			return nil, bad
		}
		hash := strings.ToLower(tx.Txid)
		if seen[hash] {
			return nil, bad
		}
		seen[hash] = true
		var debit, credit, inputTotal, outputTotal int64
		inPeers, outPeers := map[string]bool{}, map[string]bool{}
		for _, in := range tx.Vin {
			p := in.Prevout
			if p == nil {
				if in.IsCoinbase {
					continue
				}
				return nil, bad
			}
			if p.Value == nil || *p.Value < 0 || *p.Value > bitcoinMaxSats-inputTotal {
				return nil, bad
			}
			inputTotal += *p.Value
			if p.Address == address {
				debit += *p.Value
			} else if p.Address != "" {
				inPeers[p.Address] = true
			}
		}
		for _, out := range tx.Vout {
			if out.Value == nil || *out.Value < 0 || *out.Value > bitcoinMaxSats-outputTotal {
				return nil, bad
			}
			outputTotal += *out.Value
			if out.Address == address {
				credit += *out.Value
			} else if out.Address != "" {
				outPeers[out.Address] = true
			}
		}
		if debit == 0 && credit == 0 {
			continue
		}
		record := infra.TransactionRecord{AccountID: accountID, Chain: "BTC", Hash: hash, Status: "confirmed", CreatedAt: tx.Status.Time}
		amount := credit - debit
		if amount > 0 {
			record.Direction = "in"
			record.ToAddress = address
			if len(inPeers) == 1 {
				for peer := range inPeers {
					record.FromAddress = peer
				}
			}
		} else {
			record.Direction = "out"
			record.FromAddress = address
			if len(outPeers) == 1 {
				for peer := range outPeers {
					record.ToAddress = peer
				}
			}
			amount = -amount
		}
		record.AmountDisplay = decimal(big.NewInt(amount), 8) + " BTC"
		rows = append(rows, record)
	}
	return rows, nil
}
