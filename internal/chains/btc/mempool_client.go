package btc

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"dogwallet/internal/infra"

	"github.com/btcsuite/btcd/btcutil"
	"github.com/btcsuite/btcd/chaincfg"
	"github.com/btcsuite/btcd/wire"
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

func addressUTXOEndpoint(baseURL, address string) (string, error) {
	a, err := btcutil.DecodeAddress(strings.TrimSpace(address), &chaincfg.MainNetParams)
	if err != nil || !a.IsForNet(&chaincfg.MainNetParams) {
		return "", errors.New("需要有效的 Bitcoin 主网地址")
	}
	if _, raw := a.(*btcutil.AddressPubKey); raw {
		return "", errors.New("不能使用原始公钥")
	}
	return strings.TrimRight(baseURL, "/") + "/address/" + url.PathEscape(a.EncodeAddress()) + "/utxo", nil
}

func TransactionID(rawTxHex string) (string, error) {
	raw, err := hex.DecodeString(strings.TrimSpace(rawTxHex))
	if err != nil {
		return "", err
	}
	tx := wire.NewMsgTx(wire.TxVersion)
	if err := tx.Deserialize(bytes.NewReader(raw)); err != nil {
		return "", err
	}
	return tx.TxHash().String(), nil
}

type snapshotUTXO struct {
	UTXO
	Confirmed bool
}

func decodeAddressSnapshot(r io.Reader) ([]snapshotUTXO, error) {
	const limit = 16 << 20
	raw, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > limit {
		return nil, errors.New("UTXO 响应超出大小限制")
	}
	var items []struct {
		TxID   string  `json:"txid"`
		Vout   *uint32 `json:"vout"`
		Value  *int64  `json:"value"`
		Status struct {
			Confirmed *bool `json:"confirmed"`
		} `json:"status"`
	}
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, err
	}
	if items == nil {
		return nil, errors.New("缺少 BTC 输入列表")
	}
	inputs := make([]UTXO, 0, len(items))
	confirmed := make([]bool, 0, len(items))
	for _, item := range items {
		if item.Vout == nil || item.Value == nil || item.Status.Confirmed == nil {
			return nil, errors.New("BTC 输入缺少必要字段")
		}
		if *item.Value == 0 {
			continue
		}
		inputs = append(inputs, UTXO{TxID: item.TxID, Vout: *item.Vout, ValueSats: *item.Value})
		confirmed = append(confirmed, *item.Status.Confirmed)
	}
	normalized, err := validatedInputs(inputs)
	if err != nil {
		return nil, err
	}
	out := make([]snapshotUTXO, len(normalized))
	for i, u := range normalized {
		out[i] = snapshotUTXO{UTXO: u, Confirmed: confirmed[i]}
	}
	return out, nil
}

func (c *MempoolClient) GetAddressUTXOs(ctx context.Context, address string, confirmedOnly bool) ([]UTXO, error) {
	if _, err := addressUTXOEndpoint("https://mempool.space/api", address); err != nil {
		return nil, err
	}
	var result []UTXO
	err := c.pool.Execute(c.poolKey, func(baseURL string) error {
		endpoint, err := addressUTXOEndpoint(baseURL, address)
		if err != nil {
			return err
		}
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
		items, err := decodeAddressSnapshot(resp.Body)
		if err != nil {
			return err
		}
		result = result[:0]
		for _, item := range items {
			if confirmedOnly && !item.Confirmed {
				continue
			}
			result = append(result, item.UTXO)
		}
		return nil
	})
	return result, err
}

func (c *MempoolClient) BroadcastTx(ctx context.Context, rawTxHex string) (string, error) {
	rawTxHex = strings.TrimSpace(rawTxHex)
	expected, err := TransactionID(rawTxHex)
	if err != nil {
		return "", err
	}
	var broadcastedTxID string
	var consensusErr error
	err = c.pool.Execute(c.poolKey, func(baseURL string) error {
		endpoint := fmt.Sprintf("%s/tx", strings.TrimRight(baseURL, "/"))
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewBufferString(rawTxHex))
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
	if broadcastedTxID != expected {
		return "", errors.New("节点返回的交易哈希不匹配")
	}
	return broadcastedTxID, nil
}
