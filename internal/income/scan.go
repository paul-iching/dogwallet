// Package income discovers finalized receipts via the configured read-only nodes.
package income

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"

	"dogwallet/internal/infra"

	"github.com/ethereum/go-ethereum/rpc"
)

type Network struct {
	BitcoinAddresses             []string
	Key, Family, Address, Symbol string
	ID                           uint64
	Decimals                     uint8
	Contracts                    []string
}
type Receipt struct {
	Hash, Asset, From, Amount string
	Time                      int64
}
type Caller interface {
	CallContext(context.Context, any, string, ...any) error
}

var bad = errors.New("无效链上数据")

func decimal(n *big.Int, d uint8) string {
	if n == nil {
		return "0"
	}
	s := n.String()
	if d == 0 {
		return s
	}
	if len(s) <= int(d) {
		s = strings.Repeat("0", int(d)+1-len(s)) + s
	}
	i := len(s) - int(d)
	return strings.TrimRight(strings.TrimRight(s[:i]+"."+s[i:], "0"), ".")
}
func Scan(ctx context.Context, pool *infra.RPCPool, n Network, cursor uint64) ([]Receipt, uint64, error) {
	key := n.Key
	if n.Family == "SOL" {
		key = "sol_mainnet"
	}
	if n.Family == "BTC" {
		key = "btc_mempool_api"
	}
	var rows []Receipt
	var next uint64
	err := pool.Execute(key, func(endpoint string) error {
		var e error
		if n.Family == "BTC" {
			req, err := http.NewRequestWithContext(ctx, "GET", strings.TrimRight(endpoint, "/")+"/address/"+url.PathEscape(n.Address)+"/txs/chain", nil)
			if err != nil {
				return err
			}
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				return err
			}
			defer res.Body.Close()
			if res.StatusCode != 200 {
				return fmt.Errorf("BTC HTTP %d", res.StatusCode)
			}
			rows, e = bitcoin(io.LimitReader(res.Body, 16<<20), n.Address, n.BitcoinAddresses...)
			return e
		}
		client, err := rpc.DialContext(ctx, endpoint)
		if err != nil {
			return err
		}
		defer client.Close()
		if n.Family == "SOL" {
			rows, e = solanaReceipts(ctx, client, n.Address)
		} else {
			rows, next, e = evmReceipts(ctx, client, n, cursor)
		}
		return e
	})
	return rows, next, err
}
func bitcoin(r io.Reader, address string, others ...string) ([]Receipt, error) {
	owned := map[string]bool{address: true}
	for _, addr := range others {
		if addr != "" {
			owned[addr] = true
		}
	}
	type output struct {
		Address string `json:"scriptpubkey_address"`
		Value   int64
	}
	var txs []struct {
		Txid   string
		Vin    []struct{ Prevout *output }
		Vout   []output
		Status struct {
			Confirmed bool
			Time      int64 `json:"block_time"`
		}
	}
	if err := json.NewDecoder(r).Decode(&txs); err != nil {
		return nil, err
	}
	var rows []Receipt
	for _, tx := range txs {
		if !tx.Status.Confirmed || tx.Status.Time <= 0 {
			continue
		}
		if b, err := hex.DecodeString(tx.Txid); err != nil || len(b) != 32 {
			return nil, bad
		}
		var total int64
		var own bool
		for _, in := range tx.Vin {
			if in.Prevout != nil && owned[in.Prevout.Address] {
				own = true
			}
		}
		if own {
			continue
		} // change
		for _, out := range tx.Vout {
			if owned[out.Address] {
				if out.Value < 0 || out.Value > 2100000000000000-total {
					return nil, bad
				}
				total += out.Value
			}
		}
		if total > 0 {
			rows = append(rows, Receipt{tx.Txid, "BTC", "", decimal(big.NewInt(total), 8) + " BTC", tx.Status.Time})
		}
	}
	return rows, nil
}
