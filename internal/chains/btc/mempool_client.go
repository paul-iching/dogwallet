package btc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"dogwallet/internal/infra"
)

type RecommendedFees struct {
	FastestFee  int64 `json:"fastestFee"`
	HalfHourFee int64 `json:"halfHourFee"`
	HourFee     int64 `json:"hourFee"`
	EconomyFee  int64 `json:"economyFee"`
	MinimumFee  int64 `json:"minimumFee"`
}

type MempoolClient struct {
	pool       *infra.RPCPool
	poolKey    string
	httpClient *http.Client
}

func NewMempoolClient(pool *infra.RPCPool, baseURLs []string) *MempoolClient {
	if len(baseURLs) == 0 {
		baseURLs = []string{"https://mempool.space/api", "https://blockstream.info/api"}
	}
	const key = "btc_mempool_api"
	pool.RegisterEndpoints(key, baseURLs)
	return &MempoolClient{pool: pool, poolKey: key, httpClient: &http.Client{Timeout: 12 * time.Second}}
}

func (c *MempoolClient) GetAddressUTXOs(ctx context.Context, address string, confirmedOnly bool) ([]UTXO, error) {
	var result []UTXO
	err := c.pool.Execute(c.poolKey, func(baseURL string) error {
		endpoint := fmt.Sprintf("%s/address/%s/utxo", strings.TrimRight(baseURL, "/"), strings.TrimSpace(address))
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return err
		}
		resp, err := c.httpClient.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("查询 UTXO 失败 HTTP %d", resp.StatusCode)
		}
		var rawItems []struct {
			TxID   string `json:"txid"`
			Vout   uint32 `json:"vout"`
			Value  int64  `json:"value"`
			Status struct {
				Confirmed bool `json:"confirmed"`
			} `json:"status"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&rawItems); err != nil {
			return err
		}
		for _, item := range rawItems {
			if confirmedOnly && !item.Status.Confirmed {
				continue
			}
			result = append(result, UTXO{TxID: item.TxID, Vout: item.Vout, ValueSats: item.Value})
		}
		return nil
	})
	return result, err
}

func (c *MempoolClient) BroadcastTx(ctx context.Context, rawTxHex string) (string, error) {
	var broadcastedTxID string
	var consensusErr error
	err := c.pool.Execute(c.poolKey, func(baseURL string) error {
		endpoint := fmt.Sprintf("%s/tx", strings.TrimRight(baseURL, "/"))
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewBufferString(strings.TrimSpace(rawTxHex)))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "text/plain")
		resp, err := c.httpClient.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		bodyText := strings.TrimSpace(string(bodyBytes))
		if resp.StatusCode == http.StatusOK {
			broadcastedTxID = bodyText
			return nil
		}
		if resp.StatusCode == http.StatusBadRequest {
			consensusErr = fmt.Errorf("节点拒绝广播交易: %s", bodyText)
			return nil
		}
		return fmt.Errorf("广播异常 HTTP %d: %s", resp.StatusCode, bodyText)
	})
	if consensusErr != nil {
		return "", consensusErr
	}
	if err != nil {
		return "", err
	}
	if len(broadcastedTxID) != 64 {
		return "", errors.New("返回异常 TxID")
	}
	return broadcastedTxID, nil
}
