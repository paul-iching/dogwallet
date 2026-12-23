package pages

import (
	"context"
	"fmt"
	"sync"
	"time"

	"dogwallet/internal/chains/btc"
	"dogwallet/internal/chains/evm"
	"dogwallet/internal/infra"
	"dogwallet/internal/model"
	"dogwallet/internal/ui/components"
	"dogwallet/internal/vault"
	"github.com/egoist/mygo/ui"
	"github.com/ethereum/go-ethereum/ethclient"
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
	FromAddress   string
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

func (tx HistoryTxItem) CanReplace() bool {
	return tx.Status == TxStatusPending && tx.Direction == "out" && tx.Chain == "ETH"
}

func (tx HistoryTxItem) DisplayAmount(hidden bool) string {
	if hidden {
		return "****"
	}
	return tx.AmountDisplay
}

func (tx HistoryTxItem) DisplayFee(hidden bool) string {
	if hidden {
		return "****"
	}
	return tx.FeeDisplay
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
	onRender func()
}

func NewHistoryView(v *vault.Manager, e *evm.Service, p *infra.RPCPool) *HistoryView {
	return &HistoryView{vaultMgr: v, evmSvc: e, rpcPool: p, Modal: ReplaceModalState{TargetFeeRate: "25"}}
}

func (h *HistoryView) SetRenderHook(fn func()) { h.onRender = fn }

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

func (h *HistoryView) ClearInMemory() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.Txs = nil
	h.Modal = ReplaceModalState{TargetFeeRate: "25"}
	h.Toast = ""
}

func (h *HistoryView) Render(ctx *ui.Context, activeAcc model.AccountMeta, hideBalance bool, onNavigate func(string)) {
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
		components.Title(ctx, "交易记录")
		if toastMsg != "" {
			components.Alert(ctx, toastMsg)
		}
		for i := range txsSnapshot {
			tx := txsSnapshot[i]
			components.Card(ctx, func() {
				components.Text(ctx, fmt.Sprintf("[%s] %s (%s)", tx.Chain, tx.Hash, tx.Status))
				components.Text(ctx, fmt.Sprintf("金额: %s | 手续费: %s", tx.DisplayAmount(hideBalance), tx.DisplayFee(hideBalance)))
				if tx.CanReplace() && activeAcc.Type != model.AccountWatchOnly {
					components.Row(ctx, func() {
						components.Button(ctx, "加速", func() { h.openReplaceModal(ActionSpeedUp, &tx) })
						components.SecondaryButton(ctx, "取消", func() { h.openReplaceModal(ActionCancel, &tx) })
					})
				}
			})
		}
		if modalOpen && targetTx != nil {
			components.Modal(ctx, func() {
				components.Title(ctx, string(modalAction))
				components.Text(ctx, fmt.Sprintf("原哈希 %s", targetTx.Hash))
				components.Text(ctx, fmt.Sprintf("Chain ID %d · Nonce %d", targetTx.ChainID, targetTx.Nonce))
				components.Text(ctx, "收款 "+targetTx.ToAddress)
				components.Text(ctx, "金额 "+targetTx.DisplayAmount(hideBalance)+" · 费用 "+targetTx.DisplayFee(hideBalance))
				components.Text(ctx, "取消请求使用同一 Nonce 替换。原交易仍可能先确认。")
				components.PasswordInput(ctx, "输入解锁密码", &h.Modal.PasswordInput)
				if modalErr != "" {
					components.Alert(ctx, modalErr)
				}
				if !submitting {
					components.Row(ctx, func() {
						components.Button(ctx, "确认提交", func() { h.submitReplaceAsync(activeAcc) })
						components.SecondaryButton(ctx, "关闭", func() { h.closeModal() })
					})
				}
			})
		}
		components.BottomNav(ctx, "history", onNavigate)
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

func (h *HistoryView) submitReplaceAsync(acc model.AccountMeta) {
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
		if h.onRender != nil {
			h.onRender()
		}
	}()
}
