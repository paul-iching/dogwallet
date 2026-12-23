package infra

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/gagliardetto/solana-go"
	"github.com/gagliardetto/solana-go/rpc"
)

type TrackedTxStatus string

const (
	StatusPending   TrackedTxStatus = "pending"
	StatusConfirmed TrackedTxStatus = "confirmed"
	StatusReplaced  TrackedTxStatus = "replaced"
	StatusFailed    TrackedTxStatus = "failed"
)

type TrackedTx struct {
	AccountID   string
	Hash        string
	Chain       string
	ChainID     uint64
	FromAddress string
	Nonce       uint64
	FirstInput  string
	CreatedAt   int64
}

type TxUpdateEvent struct {
	AccountID string
	Hash      string
	Chain     string
	NewStatus TrackedTxStatus
	Message   string
}

type TxTracker struct {
	mu             sync.Mutex
	pending        map[string]TrackedTx
	rpcPool        *RPCPool
	mempoolBaseURL string
	httpClient     *http.Client
	onUpdate       func(ev TxUpdateEvent) error
	stopCh         chan struct{}
}

func NewTxTracker(pool *RPCPool, mempoolBaseURL string, onUpdate func(ev TxUpdateEvent) error) *TxTracker {
	if mempoolBaseURL == "" {
		mempoolBaseURL = "https://mempool.space/api"
	}
	return &TxTracker{
		pending:        make(map[string]TrackedTx),
		rpcPool:        pool,
		mempoolBaseURL: mempoolBaseURL,
		httpClient:     &http.Client{Timeout: 10 * time.Second},
		onUpdate:       onUpdate,
		stopCh:         make(chan struct{}),
	}
}

func (t *TxTracker) Track(tx TrackedTx) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if tx.CreatedAt == 0 {
		tx.CreatedAt = time.Now().Unix()
	}
	t.pending[tx.Hash] = tx
}

func (t *TxTracker) Start(interval time.Duration) {
	if interval <= 0 {
		interval = 6 * time.Second
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-t.stopCh:
				return
			case <-ticker.C:
				t.pollAll()
			}
		}
	}()
}

func (t *TxTracker) Stop() {
	close(t.stopCh)
}

func (t *TxTracker) pollAll() {
	t.mu.Lock()
	if len(t.pending) == 0 {
		t.mu.Unlock()
		return
	}
	snapshot := make([]TrackedTx, 0, len(t.pending))
	for _, tx := range t.pending {
		snapshot = append(snapshot, tx)
	}
	t.mu.Unlock()

	for _, tx := range snapshot {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		var (
			nextStatus TrackedTxStatus
			msg        string
			changed    bool
		)
		switch tx.Chain {
		case "ETH":
			nextStatus, msg, changed = t.checkEVMTx(ctx, tx)
		case "BTC":
			nextStatus, msg, changed = t.checkBTCTx(ctx, tx)
		case "SOL":
			nextStatus, msg, changed = t.checkSOLTx(ctx, tx)
		}
		cancel()

		if changed {
			if t.onUpdate != nil && t.onUpdate(TxUpdateEvent{AccountID: tx.AccountID, Hash: tx.Hash, Chain: tx.Chain, NewStatus: nextStatus, Message: msg}) != nil {
				continue
			}
			t.mu.Lock()
			delete(t.pending, tx.Hash)
			t.mu.Unlock()
		}
	}
}

func (t *TxTracker) checkEVMTx(ctx context.Context, tx TrackedTx) (TrackedTxStatus, string, bool) {
	var (
		finalStatus TrackedTxStatus
		toastMsg    string
		isFinal     bool
	)
	chainKey := fmt.Sprintf("evm_%d", tx.ChainID)
	var txHash common.Hash
	if tx.ChainID == 0 || txHash.UnmarshalText([]byte(tx.Hash)) != nil {
		return "", "", false
	}

	_ = t.rpcPool.Execute(chainKey, func(rpcURL string) error {
		cli, err := ethclient.DialContext(ctx, rpcURL)
		if err != nil {
			return err
		}
		defer cli.Close()

		chainID, err := cli.ChainID(ctx)
		if err != nil || chainID == nil || !chainID.IsUint64() || chainID.Uint64() != tx.ChainID {
			return errors.New("回执网络不一致")
		}
		receipt, err := cli.TransactionReceipt(ctx, txHash)
		if err == nil && receipt != nil {
			if !validReceipt(receipt, txHash) {
				return errors.New("回执与交易不符或不完整")
			}
			isFinal = true
			if receipt.Status == types.ReceiptStatusSuccessful {
				finalStatus = StatusConfirmed
				toastMsg = fmt.Sprintf("ETH 交易已确认 (区块 #%d)", receipt.BlockNumber.Uint64())
			} else {
				finalStatus = StatusFailed
				toastMsg = "ETH 交易执行失败 (Reverted)"
			}
			return nil
		}

		// A missing receipt or consumed nonce alone cannot prove replacement.
		if err != nil && !errors.Is(err, ethereum.NotFound) {
			return err
		}

		return nil
	})
	return finalStatus, toastMsg, isFinal
}

func validReceipt(receipt *types.Receipt, hash common.Hash) bool {
	return receipt != nil && receipt.TxHash == hash && receipt.BlockHash != (common.Hash{}) && receipt.BlockNumber != nil && receipt.BlockNumber.IsUint64() && receipt.Status <= types.ReceiptStatusSuccessful
}

func (t *TxTracker) checkBTCTx(ctx context.Context, tx TrackedTx) (TrackedTxStatus, string, bool) {
	if len(tx.Hash) != 64 {
		return "", "", false
	}
	if _, e := hex.DecodeString(tx.Hash); e != nil {
		return "", "", false
	}
	url := fmt.Sprintf("%s/tx/%s", t.mempoolBaseURL, tx.Hash)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", "", false
	}
	resp, err := t.httpClient.Do(req)
	if err != nil {
		return "", "", false
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusOK {
		var data struct {
			TxID   string `json:"txid"`
			Status struct {
				Confirmed   bool   `json:"confirmed"`
				BlockHeight uint64 `json:"block_height"`
			} `json:"status"`
		}
		if json.NewDecoder(resp.Body).Decode(&data) == nil && strings.EqualFold(data.TxID, tx.Hash) && data.Status.Confirmed && data.Status.BlockHeight > 0 {
			return StatusConfirmed, fmt.Sprintf("BTC 交易已确认 (高度 #%d)", data.Status.BlockHeight), true
		}
		return "", "", false
	}

	return "", "", false
}

func RequireSolanaMainnet(ctx context.Context, client *rpc.Client) error {
	// https://docs.anza.xyz/clusters/available
	const mainnetGenesis = "5eykt4UsFv8P8NJdTREpY1vzqKqZKvdpKuc147dw2N9d"
	genesis, err := client.GetGenesisHash(ctx)
	if err != nil || genesis.String() != mainnetGenesis {
		return errors.New("无法确认 Solana 主网，请检查节点")
	}
	return nil
}

func (t *TxTracker) checkSOLTx(ctx context.Context, tx TrackedTx) (TrackedTxStatus, string, bool) {
	sig, err := solana.SignatureFromBase58(tx.Hash)
	if err != nil {
		return "", "", false
	}
	var status TrackedTxStatus
	var msg string
	_ = t.rpcPool.Execute("sol_mainnet", func(url string) error {
		client := rpc.New(url)
		defer client.Close()
		if err := RequireSolanaMainnet(ctx, client); err != nil {
			return err
		}
		res, err := client.GetSignatureStatuses(ctx, true, sig)
		if err != nil {
			return err
		}
		if res == nil || len(res.Value) == 0 || res.Value[0] == nil {
			return nil
		}
		value := res.Value[0]
		if value.ConfirmationStatus != rpc.ConfirmationStatusFinalized {
			return nil
		}
		status, msg = StatusConfirmed, "SOL 交易已确认"
		if value.Err != nil {
			status, msg = StatusFailed, "SOL 交易执行失败"
		}
		return nil
	})
	return status, msg, status != ""
}
