package income

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"dogwallet/internal/infra"
	"dogwallet/internal/model"
)

type Scanner struct {
	cache      *infra.CacheDB
	rpc        *infra.RPCPool
	btcBase    string
	httpClient *http.Client
}

func NewScanner(cache *infra.CacheDB, rpc *infra.RPCPool, btcBase string) *Scanner {
	if btcBase == "" {
		btcBase = "https://mempool.space/api"
	}
	return &Scanner{cache: cache, rpc: rpc, btcBase: strings.TrimRight(btcBase, "/"), httpClient: &http.Client{Timeout: 40 * time.Second}}
}

func (s *Scanner) SyncAccount(ctx context.Context, acc model.AccountMeta, btcAddr string) error {
	if acc.ID == "" {
		return nil
	}
	if btcAddr != "" {
		_ = s.syncBTC(ctx, acc.ID, btcAddr)
	}
	if acc.Addresses.SOL != "" {
		_ = s.syncSOL(ctx, acc)
	}
	return nil
}

func (s *Scanner) syncBTC(ctx context.Context, accountID, address string) error {
	url := fmt.Sprintf("%s/address/%s/txs", s.btcBase, address)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("btc sync http %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	var txs []struct {
		TxID   string `json:"txid"`
		Status struct {
			Confirmed bool  `json:"confirmed"`
			BlockTime int64 `json:"block_time"`
		} `json:"status"`
		Vin []struct {
			Prevout struct {
				ScriptPubKeyAddress string `json:"scriptpubkey_address"`
				Value               int64  `json:"value"`
			} `json:"prevout"`
		} `json:"vin"`
		Vout []struct {
			ScriptPubKeyAddress string `json:"scriptpubkey_address"`
			Value               int64  `json:"value"`
		} `json:"vout"`
	}
	if err := json.Unmarshal(body, &txs); err != nil {
		return err
	}
	for _, tx := range txs {
		if !tx.Status.Confirmed {
			continue
		}
		var inSats, outSats int64
		for _, vin := range tx.Vin {
			if vin.Prevout.ScriptPubKeyAddress == address {
				inSats += vin.Prevout.Value
			}
		}
		for _, vout := range tx.Vout {
			if vout.ScriptPubKeyAddress == address {
				outSats += vout.Value
			}
		}
		net := outSats - inSats
		if net <= 0 {
			continue
		}
		_ = s.cache.UpsertReceipt(accountID, "BTC", 0, tx.TxID, "BTC", fmt.Sprintf("%d sat", net), "", address, tx.Status.BlockTime)
	}
	return nil
}

func (s *Scanner) syncSOL(ctx context.Context, acc model.AccountMeta) error {
	type sigPage struct {
		Result []struct {
			Signature string `json:"signature"`
			Slot      uint64 `json:"slot"`
			Err       any    `json:"err"`
		} `json:"result"`
	}
	payload := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"getSignaturesForAddress","params":["%s",{"limit":10,"commitment":"finalized"}]}`, acc.Addresses.SOL)
	return s.rpc.Execute("sol_mainnet", func(rpcURL string) error {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, rpcURL, strings.NewReader(payload))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := s.httpClient.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		var page sigPage
		if err := json.NewDecoder(resp.Body).Decode(&page); err != nil {
			return err
		}
		for _, item := range page.Result {
			if item.Err != nil {
				continue
			}
			_ = s.cache.UpsertReceipt(acc.ID, "SOL", 0, item.Signature, "SOL", "", "", acc.Addresses.SOL, time.Now().Unix())
		}
		return nil
	})
}
