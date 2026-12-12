package pages

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/lobehub/lobe-mygo/components"
	"dogwallet/internal/chains/btc"
	"dogwallet/internal/chains/evm"
	"dogwallet/internal/infra"
	"dogwallet/internal/model"
	"dogwallet/internal/vault"
)

type TxStatus string

const (
	TxStatusPending   TxStatus = "pending"
	TxStatusConfirmed TxStatus = "confirmed"
	TxStatusReplaced  TxStatus = "replaced"
	TxStatusFailed    TxStatus = "failed"
)

type ReplaceActionType string

const (
	ActionSpeedUp ReplaceActionType = "speed_up"
	ActionCancel  ReplaceActionType = "cancel"
)

type HistoryTxItem struct {
	Hash          string
	Chain         string
	ChainID       uint64
	Direction     string
	ToAddress     string
	AmountDisplay string
	FeeDisplay    string
	Status        TxStatus
	Timestamp     int64
	Nonce         uint64
	RawTxHex      string
	PrevInputs    []btc.PrevUTXO
	CanRBF        bool
}

type ReplaceModalState struct {
	IsOpen        bool
	Action        ReplaceActionType
	TargetTx      *HistoryTxItem
	PasswordInput string
	TargetFeeRate string
	Submitting    bool
	ErrorMsg      string
}

type HistoryView struct {
	mu       sync.Mutex
	vaultMgr *vault.Manager
	evmSvc   *evm.Service
	rpcPool  *infra.RPCPool
	Txs      []HistoryTxItem
	Modal    ReplaceModalState
	Toast    string
}

func NewHistoryView(v *vault.Manager, e *evm.Service, p *infra.RPCPool) *HistoryView {
	return &HistoryView{vaultMgr: v, evmSvc: e, rpcPool: p, Modal: ReplaceModalState{TargetFeeRate: "25"}}
}

func (h *HistoryView) OnTransactionStatusUpdated(ev infra.TxUpdateEvent) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i := range h.Txs {
		if h.Txs[i].Hash == ev.Hash {
			h.Txs[i].Status = TxStatus(ev.NewStatus)
			break
		}
	}
	h.Toast = ev.Message
}

func (h *HistoryView) Render(ctx *mygo.Context, activeAcc model.AccountMeta, onBack func()) {
	h.mu.Lock()
	txsSnapshot := append([]HistoryTxItem(nil), h.Txs...)
	toastMsg := h.Toast
	modalOpen := h.Modal.IsOpen
	modalAction := h.Modal.Action
	targetTx := h.Modal.TargetTx
	submitting := h.Modal.Submitting
	modalErr := h.Modal.ErrorMsg
	h.mu.Unlock()

	components.Container(ctx, func() {
		components.Row(ctx, func() {
			components.Button(ctx, "← 返回", onBack)
			components.Title(ctx, "交易历史 (History)")
		})
		if toastMsg != "" {
			components.Alert(ctx, toastMsg)
		}
		for i := range txsSnapshot {
			tx := txsSnapshot[i]
			components.Card(ctx, func() {
				components.Text(ctx, fmt.Sprintf("[%s] %s (%s)", tx.Chain, tx.Hash, tx.Status))
				components.Text(ctx, fmt.Sprintf("金额: %s | 手续费: %s", tx.AmountDisplay, tx.FeeDisplay))
				if tx.Status == TxStatusPending && tx.Direction == "out" {
					components.Row(ctx, func() {
						components.Button(ctx, "⚡ 加速", func() { h.openReplaceModal(ActionSpeedUp, &tx) })
						components.Button(ctx, "✕ 取消", func() { h.openReplaceModal(ActionCancel, &tx) })
					})
				}
			})
		}
		if modalOpen && targetTx != nil {
			components.Modal(ctx, func() {
				components.Title(ctx, string(modalAction))
				components.PasswordInput(ctx, "输入解锁密码", &h.Modal.PasswordInput)
				if modalErr != "" {
					components.Alert(ctx, modalErr)
				}
				if !submitting {
					components.Row(ctx, func() {
						components.Button(ctx, "确认提交", func() { h.submitReplaceAsync(ctx, activeAcc) })
						components.Button(ctx, "关闭", func() { h.closeModal() })
					})
				}
			})
		}
	})
}

func (h *HistoryView) openReplaceModal(action ReplaceActionType, tx *HistoryTxItem) {
	h.mu.Lock()
	defer h.mu.Unlock()
	tc := *tx
	h.Modal = ReplaceModalState{IsOpen: true, Action: action, TargetTx: &tc, TargetFeeRate: "25"}
}

func (h *HistoryView) closeModal() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.Modal.IsOpen = false
	h.Modal.PasswordInput = ""
}

func (h *HistoryView) submitReplaceAsync(uiCtx *mygo.Context, acc model.AccountMeta) {
	h.mu.Lock()
	if h.Modal.Submitting || h.Modal.TargetTx == nil {
		h.mu.Unlock()
		return
	}
	h.Modal.Submitting = true
	pwd := h.Modal.PasswordInput
	h.Modal.PasswordInput = ""
	action := h.Modal.Action
	target := *h.Modal.TargetTx
	h.mu.Unlock()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		var newHash string
		err := h.vaultMgr.WithDecryptedSecret(acc.ID, target.Chain, pwd, func(secret []byte) error {
			if target.Chain == "ETH" {
				return h.rpcPool.Execute(fmt.Sprintf("evm_%d", target.ChainID), func(rpcURL string) error {
					cli, err := ethclient.DialContext(ctx, rpcURL)
					if err != nil {
						return err
					}
					defer cli.Close()
					var res *evm.BumpResult
					if action == ActionSpeedUp {
						res, err = evm.SpeedUpTransaction(ctx, cli, string(secret), target.Hash)
					} else {
						res, err = evm.CancelTransaction(ctx, cli, string(secret), target.Hash)
					}
					if err != nil {
						return err
					}
					newHash = res.NewTxHash
					return nil
				})
			}
			return nil
		})
		h.mu.Lock()
		h.Modal.Submitting = false
		if err != nil {
			h.Modal.ErrorMsg = err.Error()
		} else {
			h.Modal.IsOpen = false
			h.Toast = "替换交易已广播: " + newHash
		}
		h.mu.Unlock()
		uiCtx.RequestRender()
	}()
}
