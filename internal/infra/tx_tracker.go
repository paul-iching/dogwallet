package infra

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/gagliardetto/solana-go"
	solanarpc "github.com/gagliardetto/solana-go/rpc"
)

const solSignatureExpirySeconds int64 = 90

type TrackedTxStatus string

const (
	StatusPending   TrackedTxStatus = "pending"
	StatusConfirmed TrackedTxStatus = "confirmed"
	StatusReplaced  TrackedTxStatus = "replaced"
	StatusFailed    TrackedTxStatus = "failed"
)

type TrackedTx struct {
	Hash        string
	Chain       string
	ChainID     uint64
	FromAddress string
	Nonce       uint64
	FirstInput  string
	CreatedAt   int64
}

type TxUpdateEvent struct {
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
	onUpdate       func(ev TxUpdateEvent)
	stopCh         chan struct{}
}

func NewTxTracker(pool *RPCPool, mempoolBaseURL string, onUpdate func(ev TxUpdateEvent)) *TxTracker {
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
			t.mu.Lock()
			delete(t.pending, tx.Hash)
			t.mu.Unlock()
			if t.onUpdate != nil {
				t.onUpdate(TxUpdateEvent{Hash: tx.Hash, Chain: tx.Chain, NewStatus: nextStatus, Message: msg})
			}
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
	txHash := common.HexToHash(tx.Hash)

	_ = t.rpcPool.Execute(chainKey, func(rpcURL string) error {
		cli, err := ethclient.DialContext(ctx, rpcURL)
		if err != nil {
			return err
		}
		defer cli.Close()

		receipt, err := cli.TransactionReceipt(ctx, txHash)
		if err == nil && receipt != nil {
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

		if tx.FromAddress != "" {
			confirmedNonce, err := cli.NonceAt(ctx, common.HexToAddress(tx.FromAddress), nil)
			if err == nil && confirmedNonce > tx.Nonce {
				isFinal = true
				finalStatus = StatusReplaced
				toastMsg = fmt.Sprintf("ETH 交易 (Nonce #%d) 已被新交易替换", tx.Nonce)
				return nil
			}
		}
		return nil
	})
	return finalStatus, toastMsg, isFinal
}

func interpretSOLSignatureStatus(st *solanarpc.SignatureStatusesResult, createdAt, now int64) (TrackedTxStatus, string, bool) {
	if st == nil {
		if now-createdAt > solSignatureExpirySeconds {
			return StatusFailed, "SOL 交易已过期或未上链", true
		}
		return "", "", false
	}
	if st.Err != nil {
		return StatusFailed, "SOL 交易执行失败", true
	}
	switch st.ConfirmationStatus {
	case solanarpc.ConfirmationStatusFinalized, solanarpc.ConfirmationStatusConfirmed:
		return StatusConfirmed, fmt.Sprintf("SOL 交易已确认 (slot #%d)", st.Slot), true
	default:
		return "", "", false
	}
}

func (t *TxTracker) checkSOLTx(ctx context.Context, tx TrackedTx) (TrackedTxStatus, string, bool) {
	sig, err := solana.SignatureFromBase58(tx.Hash)
	if err != nil {
		return StatusFailed, "无效的 Solana 交易签名", true
	}

	var (
		st      *solanarpc.SignatureStatusesResult
		queried bool
	)
	_ = t.rpcPool.Execute("sol_mainnet", func(rpcURL string) error {
		client := solanarpc.New(rpcURL)
		out, err := client.GetSignatureStatuses(ctx, true, sig)
		if err != nil {
			return err
		}
		queried = true
		if out != nil && len(out.Value) > 0 {
			st = out.Value[0]
		}
		return nil
	})
	if !queried {
		return "", "", false
	}
	return interpretSOLSignatureStatus(st, tx.CreatedAt, time.Now().Unix())
}

func (t *TxTracker) checkBTCTx(ctx context.Context, tx TrackedTx) (TrackedTxStatus, string, bool) {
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
			Status struct {
				Confirmed   bool   `json:"confirmed"`
				BlockHeight uint64 `json:"block_height"`
			} `json:"status"`
		}
		if json.NewDecoder(resp.Body).Decode(&data) == nil && data.Status.Confirmed {
			return StatusConfirmed, fmt.Sprintf("BTC 交易已确认 (高度 #%d)", data.Status.BlockHeight), true
		}
		return "", "", false
	}

	if resp.StatusCode == http.StatusNotFound && time.Now().Unix()-tx.CreatedAt > 120 {
		return StatusReplaced, "BTC 交易已从内存池移除或被替换", true
	}
	return "", "", false
}
