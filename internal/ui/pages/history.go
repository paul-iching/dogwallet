package pages

import (
	"context"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gagliardetto/solana-go"
	"github.com/lobehub/lobe-mygo/pkg/lucide"
	"github.com/lobehub/lobe-mygo/pkg/theme"

	"dogwallet/internal/chains/btc"
	"dogwallet/internal/chains/evm"
	"dogwallet/internal/infra"
	"dogwallet/internal/model"
	"dogwallet/internal/ui/components"
	"dogwallet/internal/vault"

	mygo "github.com/egoist/mygo/ui"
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

type ReplaceModalState struct {
	IsOpen        bool
	Action        ReplaceActionType
	TargetTx      *HistoryTxItem
	PasswordInput string
	plan          *evm.Replacement
	previewing    bool
	Submitting    bool
	ErrorMsg      string
}

type HistoryView struct {
	Tracker                            *infra.TxTracker
	note, noteStatus                   string
	mu                                 sync.Mutex
	vaultMgr                           *vault.Manager
	evmSvc                             *evm.Service
	rpcPool                            *infra.RPCPool
	Txs                                []HistoryTxItem
	Modal                              ReplaceModalState
	Toast                              string
	more                               bool
	query, filter, direction, expanded string
}

func NewHistoryView(v *vault.Manager, e *evm.Service, p *infra.RPCPool) *HistoryView {
	return &HistoryView{vaultMgr: v, evmSvc: e, rpcPool: p}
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

func (h *HistoryView) Render(ctx *mygo.Context, cache *infra.CacheDB, activeAcc model.AccountMeta, hidden bool, network, scope string, onBack func(), load func(int) ([]HistoryTxItem, bool, error), choose ...func() bool) {
	h.mu.Lock()
	var txsSnapshot []HistoryTxItem
	for _, tx := range h.Txs {
		if tx.MatchesBitcoinAddress(activeAcc.Addresses.BTC) && (network == "" || tx.NetworkKey() == network) && (h.direction == "" || h.direction == tx.Direction) && tx.matches(h.query, h.filter) {
			txsSnapshot = append(txsSnapshot, tx)
		}
	}
	offset, more := len(h.Txs), h.more
	toastMsg := h.Toast
	modalOpen := h.Modal.IsOpen
	modalAction := h.Modal.Action
	targetTx := h.Modal.TargetTx
	submitting := h.Modal.Submitting
	plan, loading := h.Modal.plan, h.Modal.previewing
	modalErr := h.Modal.ErrorMsg
	h.mu.Unlock()

	sort.SliceStable(txsSnapshot, func(i, j int) bool { return txsSnapshot[i].Timestamp > txsSnapshot[j].Timestamp })
	components.Container(ctx, func() {
		components.Header(ctx, "交易记录", onBack)
		if len(choose) > 0 && choose[0]() {
			return
		}
		components.Line(ctx, func() {
			mygo.Text(ctx, activeAcc.Name+" · "+scope).SingleLine().Grow(1).MinWidth(0).FontSize(13).TextColor(theme.TokensOf(ctx).TextSecondary)
			components.Caption(ctx, fmt.Sprintf("%d 条记录", len(txsSnapshot)))
		})
		components.Search(ctx, "搜索网络、币种、地址或哈希", &h.query)
		components.Line(ctx, func() {
			for _, f := range []struct{ key, label string }{{"", "全部方向"}, {"in", "收款"}, {"out", "发送"}} {
				components.Segment(ctx, f.label, h.direction == f.key, func() { h.direction = f.key; h.expanded = "" })
			}
		})
		mygo.Row(ctx).FillWidth().Gap(3).Children(func() {
			for _, f := range []struct{ key, label string }{{"", "全部"}, {"pending", "待确认"}, {"confirmed", "已确认"}, {"failed", "失败"}, {"replaced", "已替换"}} {
				components.Segment(ctx, f.label, h.filter == f.key, func() { h.filter = f.key; h.expanded = "" })
			}
		})
		if more {
			components.Caption(ctx, fmt.Sprintf("已加载最近 %d 笔本地记录，筛选仅作用于已加载记录。", offset))
		}
		if toastMsg != "" {
			components.Alert(ctx, toastMsg)
		}
		if len(txsSnapshot) == 0 {
			components.Card(ctx, func() {
				if h.query != "" || h.filter != "" || h.direction != "" {
					components.Section(ctx, "没有匹配的交易", "试试其他地址、方向或交易状态。")
					components.Button(ctx, "重置筛选", h.ResetFilter)
				} else {
					components.Section(ctx, "暂无交易记录", "近期已确认链上交易和本钱包发起的转账会显示在这里。")
				}
			})
		}
		previousDay := ""
		for i := range txsSnapshot {
			tx := txsSnapshot[i]
			day := time.Unix(tx.Timestamp, 0).Format("2006 年 1 月 2 日")
			if tx.Timestamp <= 0 {
				day = "时间未知"
			}
			if day != previousDay {
				components.Label(ctx, day)
				previousDay = day
			}
			key, noteKey := tx.detailKeys(activeAcc.ID)
			open := h.expanded == key
			components.Card(ctx, func() {
				row := mygo.ButtonBase(ctx).FillWidth().AlignItems(mygo.Center).Gap(8).Radius(10).Cursor(mygo.CursorPointer)
				if row.Hovered() {
					row.Background(theme.TokensOf(ctx).BgContainerSecondary)
				}
				row.Children(func() {
					mygo.Column(ctx).Grow(1).MinWidth(0).Children(func() { TxSummary(ctx, tx, hidden) })
					icon := lucide.ChevronDown()
					if open {
						icon = lucide.ChevronUp()
					}
					mygo.Icon(ctx, icon).Size(16, 16).TextColor(theme.TokensOf(ctx).TextSecondary)
				})
				if row.Clicked() {
					if open {
						h.expanded = ""
					} else {
						h.openDetail(tx, cache, activeAcc.ID)
					}
					ctx.Invalidate()
				}
				if !open {
					return
				}
				components.Divider(ctx)
				if !hidden {
					label := "完整数量"
					if tx.Chain == "BTC" && tx.FeeDisplay == "" {
						label = "当前地址净变动（含费用影响）"
					}
					components.Label(ctx, label)
					components.Text(ctx, strings.SplitN(tx.AmountDisplay, " · ", 2)[0])
				}
				if _, token, ok := strings.Cut(tx.AmountDisplay, " · "); ok {
					components.Label(ctx, "合约 / Mint")
					components.CodeBlock(ctx, token)
				}
				if tx.FromAddress != "" {
					components.Label(ctx, "发送地址")
					components.CodeBlock(ctx, tx.FromAddress)
				}
				if tx.ToAddress != "" {
					components.Label(ctx, "收款地址")
					components.CodeBlock(ctx, tx.ToAddress)
				}
				if tx.FeeDisplay != "" && !hidden {
					components.Caption(ctx, "提交时费用信息 · "+tx.FeeDisplay)
				}
				components.Label(ctx, "交易哈希")
				components.CodeBlock(ctx, tx.Hash)
				components.Row(ctx, func() {
					components.Button(ctx, "复制哈希", func() {
						ctx.WriteClipboardThen(tx.Hash, func(err error) {
							h.mu.Lock()
							defer h.mu.Unlock()
							h.Toast = "交易哈希已复制"
							if err != nil {
								h.Toast = "复制失败"
							}
						})
					})
					if link := tx.explorer(); link != "" {
						components.Button(ctx, "区块浏览器 ↗", func() { ctx.OpenURL(link) })
					}
				})
				if cache != nil && tx.Hash != "" {
					components.Input(ctx, "交易备注 · 仅保存在本机", &h.note)
					components.Line(ctx, func() {
						components.Button(ctx, "保存备注", func() {
							note := strings.TrimSpace(h.note)
							if len([]rune(note)) > 120 {
								h.noteStatus = "最多 120 个字符"
								return
							}
							cache.Set(noteKey, note, 100*365*24*time.Hour)
							if saved, ok := cache.Get(noteKey); !ok || saved != note {
								h.noteStatus = "未保存，请重试"
								return
							}
							h.noteStatus = "已保存"
							if note == "" {
								h.noteStatus = "已清除"
							}
						})
						if h.noteStatus != "" {
							components.Caption(ctx, h.noteStatus)
						}
					})
				}
				if activeAcc.Type != model.AccountWatchOnly && tx.Status == TxStatusPending && tx.Direction == "out" && tx.Chain == "ETH" {
					components.Row(ctx, func() {
						components.Button(ctx, "⚡ 加速", func() { h.openReplaceModal(ActionSpeedUp, &tx) })
						components.Button(ctx, "✕ 取消", func() { h.openReplaceModal(ActionCancel, &tx) })
					})
				}
			})
		}
		if more {
			components.Button(ctx, "加载更多", func() {
				items, hasMore, err := load(offset)
				h.mu.Lock()
				defer h.mu.Unlock()
				if err != nil {
					h.Toast = "读取交易记录失败"
					return
				}
				if len(h.Txs) == offset {
					h.Txs = append(h.Txs, items...)
					h.more = hasMore
				}
			})
		}
		if modalOpen && targetTx != nil {
			components.Modal(ctx, func() {
				title := "加速交易"
				if modalAction == ActionCancel {
					title = "取消交易"
				}
				components.Title(ctx, title)
				components.Note(ctx, "替换交易仍需支付网络费。原交易可能先确认，请核对交易哈希。")
				components.CodeBlock(ctx, targetTx.Hash)
				if loading {
					components.Caption(ctx, "正在核对原交易和替换费用…")
				}
				valid := plan != nil && time.Now().Before(plan.Expires())
				if valid {
					ctx.After(time.Until(plan.Expires()))
					to, amount, _ := plan.Transfer()
					components.Caption(ctx, fmt.Sprintf("链 ID %d · Nonce %d", targetTx.ChainID, plan.Nonce()))
					components.Label(ctx, "替换交易的收款地址")
					components.CodeBlock(ctx, to)
					if to != plan.Target() {
						components.Caption(ctx, "代币合约")
						components.CodeBlock(ctx, plan.Target())
					}
					components.Text(ctx, "最小单位数量 "+amount)
					components.Text(ctx, "Gas 费用上限 "+plan.MaxFee().String()+" wei")
					components.Caption(ctx, "不含额外 L1 费用。取消时向自己发送 0。")
					if !submitting {
						components.PasswordInput(ctx, "输入解锁密码", &h.Modal.PasswordInput)
					}
				} else if plan != nil {
					h.Modal.PasswordInput = ""
					components.Caption(ctx, "预检已过期，请重新核对")
				}
				if modalErr != "" {
					components.Alert(ctx, modalErr)
				}
				if !submitting {
					components.Row(ctx, func() {
						if valid {
							components.Button(ctx, "确认提交", func() { h.submitReplaceAsync(ctx, activeAcc, cache) })
						} else if !loading {
							components.Button(ctx, "核对替换费用", func() { h.previewReplace(ctx, activeAcc) })
						}
						components.Button(ctx, "关闭", func() { h.closeModal() })
					})
				}
			}, h.closeModal)
		}
	})
}

func (h *HistoryView) openReplaceModal(action ReplaceActionType, tx *HistoryTxItem) {
	h.mu.Lock()
	defer h.mu.Unlock()
	tc := *tx
	h.Modal = ReplaceModalState{IsOpen: true, Action: action, TargetTx: &tc}
}

func (h *HistoryView) closeModal() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.Modal.IsOpen = false
	h.Modal.PasswordInput = ""
}

func (h *HistoryView) previewReplace(ctx *mygo.Context, acc model.AccountMeta) {
	h.mu.Lock()
	target, action := h.Modal.TargetTx, h.Modal.Action
	if !h.Modal.IsOpen || target == nil || h.Modal.previewing || h.Modal.Submitting || h.rpcPool == nil {
		h.mu.Unlock()
		return
	}
	h.Modal.previewing = true
	h.Modal.ErrorMsg = ""
	h.Modal.PasswordInput = ""
	h.mu.Unlock()
	services := ctx.Services()
	go func() {
		defer services.Invalidate()
		job, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		var plan *evm.Replacement
		e := h.rpcPool.Execute(target.NetworkKey(), func(url string) error {
			cli, err := ethclient.DialContext(job, url)
			if err != nil {
				return err
			}
			defer cli.Close()
			plan, err = evm.PrepareReplacement(job, cli, target.Hash, acc.Addresses.ETH, target.ChainID, action == ActionCancel)
			if err != nil {
				return err
			}
			to, _, err := plan.Transfer()
			if err != nil || plan.Nonce() != target.Nonce || action == ActionSpeedUp && !strings.EqualFold(to, target.ToAddress) {
				return fmt.Errorf("原交易不一致")
			}
			return nil
		})
		h.mu.Lock()
		defer h.mu.Unlock()
		if !h.Modal.IsOpen || h.Modal.TargetTx != target {
			return
		}
		h.Modal.previewing = false
		if e != nil {
			h.Modal.plan = nil
			h.Modal.ErrorMsg = "无法核对原交易、网络或费用，请检查链上状态"
			return
		}
		h.Modal.plan = plan
	}()
}

func (h *HistoryView) submitReplaceAsync(uiCtx *mygo.Context, acc model.AccountMeta, cache *infra.CacheDB) {
	h.mu.Lock()
	target, plan := h.Modal.TargetTx, h.Modal.plan
	if h.Modal.Submitting || !h.Modal.IsOpen || target == nil || plan == nil || !time.Now().Before(plan.Expires()) || cache == nil || h.Tracker == nil {
		h.Modal.PasswordInput = ""
		h.mu.Unlock()
		return
	}
	h.Modal.Submitting = true
	pwd := h.Modal.PasswordInput
	h.Modal.PasswordInput = ""
	cancelTx := h.Modal.Action == ActionCancel
	h.mu.Unlock()
	services := uiCtx.Services()
	go func() {
		defer services.Invalidate()
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		rec := infra.TransactionRecord{AccountID: acc.ID, Chain: "ETH", ChainID: target.ChainID, Direction: "out", FromAddress: acc.Addresses.ETH, ToAddress: target.ToAddress, AmountDisplay: target.AmountDisplay, FeeDisplay: "Gas 上限 " + plan.MaxFee().String() + " wei", Nonce: plan.Nonce(), Status: string(infra.StatusPending), CreatedAt: time.Now().Unix()}
		if cancelTx {
			rec.ToAddress = acc.Addresses.ETH
			rec.AmountDisplay = "0 (取消请求)"
		}
		persisted := false
		err := h.vaultMgr.WithDecryptedSecret(acc.ID, "ETH", pwd, func(secret []byte) error {
			return h.rpcPool.Execute(target.NetworkKey(), func(url string) error {
				if persisted {
					return fmt.Errorf("广播结果待核对")
				}
				cli, err := ethclient.DialContext(ctx, url)
				if err != nil {
					return err
				}
				defer cli.Close()
				_, err = plan.Submit(ctx, cli, string(secret), func(hash string) error {
					h.mu.Lock()
					defer h.mu.Unlock()
					if !h.Modal.IsOpen || h.Modal.TargetTx != target || h.Modal.plan != plan || ctx.Err() != nil || !time.Now().Before(plan.Expires()) {
						return fmt.Errorf("授权已失效")
					}
					pending := false
					for _, tx := range h.Txs {
						if tx.Hash == target.Hash && tx.NetworkKey() == target.NetworkKey() && tx.Status == TxStatusPending {
							pending = true
							break
						}
					}
					if !pending {
						return fmt.Errorf("原交易状态已变化")
					}
					rec.Hash = hash
					if e := cache.UpsertTransaction(rec); e != nil {
						return e
					}
					persisted = true
					return nil
				})
				return err
			})
		})
		if persisted {
			h.Tracker.Track(infra.TrackedTx{AccountID: rec.AccountID, Hash: rec.Hash, Chain: "ETH", ChainID: rec.ChainID, FromAddress: rec.FromAddress, Nonce: rec.Nonce, CreatedAt: rec.CreatedAt})
		}
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.Modal.TargetTx != target {
			return
		}
		h.Modal.Submitting = false
		if !persisted {
			h.Modal.ErrorMsg = "未提交，请检查密码与原交易状态并重新预检"
			h.Modal.plan = nil
			return
		}
		h.Modal.IsOpen = false
		h.Txs = append([]HistoryTxItem{{Hash: rec.Hash, Chain: "ETH", ChainID: rec.ChainID, Direction: "out", FromAddress: rec.FromAddress, ToAddress: rec.ToAddress, Nonce: rec.Nonce, AmountDisplay: rec.AmountDisplay, FeeDisplay: rec.FeeDisplay, Status: TxStatusPending, Timestamp: rec.CreatedAt}}, h.Txs...)
		h.Toast = "替换请求已提交，请等待链上确认"
		if err != nil {
			h.Toast = "替换交易广播结果未知，请核对交易记录，勿重复提交"
		}
	}()
}

func (h *HistoryView) SetTransactions(items []HistoryTxItem) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.more = len(items) > 50
	h.Txs = items[:min(50, len(items))]
	h.note, h.noteStatus = "", ""
	h.query, h.filter, h.Toast, h.direction, h.expanded = "", "", "", "", ""
	h.Modal = ReplaceModalState{}
}

func (h *HistoryView) AddTransaction(item HistoryTxItem) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.Txs = append([]HistoryTxItem{item}, h.Txs...)
}

func (h *HistoryView) Recent(limit int) []HistoryTxItem {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]HistoryTxItem(nil), h.Txs[:min(limit, len(h.Txs))]...)
}
func TxSummary(ctx *mygo.Context, tx HistoryTxItem, hidden bool) {
	label := map[TxStatus]string{TxStatusPending: "待确认", TxStatusConfirmed: "已确认", TxStatusReplaced: "已替换", TxStatusFailed: "执行失败"}[tx.Status]
	if label == "" {
		label = string(tx.Status)
	}
	t := theme.TokensOf(ctx)
	amount, _, _ := strings.Cut(tx.AmountDisplay, " · ")
	if hidden {
		amount = "••••"
	}
	direction, icon, ink := "转账", lucide.History(), t.TextSecondary
	if tx.Direction == "in" {
		direction, icon, ink = "收款", lucide.ArrowDownLeft(), t.Success
	}
	if tx.Direction == "out" {
		direction, icon, ink = "发送", lucide.ArrowUpRight(), t.Text
	}
	status := t.TextSecondary
	switch tx.Status {
	case TxStatusConfirmed:
		status = t.Success
	case TxStatusPending:
		status = t.Warning
	case TxStatusFailed:
		status = t.Error
	}
	stamp := time.Unix(tx.Timestamp, 0).Format("01-02 15:04")
	peer := tx.ToAddress
	if tx.Direction == "in" {
		peer = tx.FromAddress
	}
	if len(peer) > 14 {
		stamp = time.Unix(tx.Timestamp, 0).Format("15:04") + " · " + peer[:5] + "…" + peer[len(peer)-4:]
	}
	if tx.Timestamp <= 0 {
		stamp = "时间未知"
	}
	components.Line(ctx, func() {
		mygo.Box(ctx).Size(36, 36).Radius(18).Center().Background(ink.Alpha(.10)).Children(func() { mygo.Icon(ctx, icon).Size(20, 20).TextColor(ink) })
		mygo.Column(ctx).Grow(1).MinWidth(0).Gap(5).Children(func() {
			mygo.Text(ctx, direction+" · "+tx.networkName()).FontWeight(600).SingleLine()
			mygo.Text(ctx, stamp).FontSize(12).TextColor(t.TextSecondary).SingleLine()
		})
		mygo.Column(ctx).MaxWidthPercent(48).AlignItems(mygo.End).Gap(4).Children(func() {
			amountInk := t.Text
			if tx.Direction == "in" && tx.Status == TxStatusConfirmed {
				amountInk = t.Success
			}
			mygo.Text(ctx, amount).FontWeight(650).TextColor(amountInk).SingleLine()
			components.Tag(ctx, label, status)
		})
	})
}

func (tx HistoryTxItem) NetworkKey() string {
	if tx.Chain == "ETH" {
		return fmt.Sprintf("evm_%d", tx.ChainID)
	}
	return tx.Chain
}

func (tx HistoryTxItem) detailKeys(account string) (string, string) {
	return fmt.Sprintf("%s/%s/%s/%s/%s", tx.NetworkKey(), tx.Hash, tx.Direction, tx.AmountDisplay, tx.FromAddress), "tx-note:v1:" + account + ":" + tx.NetworkKey() + ":" + tx.Hash
}
func (h *HistoryView) openDetail(tx HistoryTxItem, cache *infra.CacheDB, account string) {
	key, noteKey := tx.detailKeys(account)
	h.expanded = key
	h.note, h.noteStatus = "", ""
	if cache != nil && tx.Hash != "" {
		h.note, _ = cache.Get(noteKey)
	}
}
func (h *HistoryView) Focus(tx HistoryTxItem, cache *infra.CacheDB, account string) {
	h.ResetFilter()
	h.query = tx.Hash
	h.openDetail(tx, cache, account)
}
func (h *HistoryView) ResetFilter() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.note, h.noteStatus = "", ""
	h.query, h.filter, h.Toast, h.direction, h.expanded = "", "", "", "", ""
	h.Modal.PasswordInput = ""
	h.Modal.IsOpen = false
}
func (tx HistoryTxItem) networkName() string {
	switch tx.NetworkKey() {
	case "evm_1":
		return "Ethereum"
	case "evm_8453":
		return "Base"
	case "evm_42161":
		return "Arbitrum"
	case "BTC":
		return "Bitcoin"
	case "SOL":
		return "Solana"
	}
	if tx.Chain == "ETH" && tx.ChainID > 0 {
		return fmt.Sprintf("EVM %d", tx.ChainID)
	}
	return tx.Chain
}
func (tx HistoryTxItem) matches(q, f string) bool {
	_, asset, _ := strings.Cut(tx.AmountDisplay, " ")
	return (f == "" || tx.Direction == f || string(tx.Status) == f) && strings.Contains(strings.ToLower(strings.Join([]string{tx.Hash, tx.FromAddress, tx.ToAddress, tx.Chain, tx.networkName(), asset}, " ")), strings.ToLower(strings.TrimSpace(q)))
}
func (tx HistoryTxItem) explorer() string {
	if tx.Chain == "SOL" {
		if len(tx.Hash) > 88 {
			return ""
		}
		if _, err := solana.SignatureFromBase58(tx.Hash); err == nil {
			return "https://solscan.io/tx/" + tx.Hash
		}
		return ""
	}
	base := map[string]string{"evm_1": "https://etherscan.io/tx/", "evm_8453": "https://basescan.org/tx/", "evm_42161": "https://arbiscan.io/tx/", "BTC": "https://mempool.space/tx/"}[tx.NetworkKey()]
	hash := tx.Hash
	if tx.Chain == "ETH" {
		if !strings.HasPrefix(hash, "0x") {
			return ""
		}
		hash = hash[2:]
	}
	if base == "" || len(hash) != 64 {
		return ""
	}
	if _, err := hex.DecodeString(hash); err != nil {
		return ""
	}
	return base + tx.Hash
}

// Refresh replaces the current window without dropping filters or a pending modal.
func (h *HistoryView) Refresh(load func(int) ([]HistoryTxItem, error)) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	size := max(50, len(h.Txs))
	items, e := load(size + 1)
	if e != nil {
		return e
	}
	h.more = len(items) > size
	h.Txs = items[:min(size, len(items))]
	return nil
}

func (tx HistoryTxItem) MatchesBitcoinAddress(address string) bool {
	if tx.Chain != "BTC" {
		return true
	}
	if address == "" {
		return false
	}
	return tx.Direction == "out" && tx.FromAddress == address || tx.Direction == "in" && tx.ToAddress == address
}

func (h *HistoryView) HasHash(hash string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, tx := range h.Txs {
		if tx.Hash == hash {
			return true
		}
	}
	return false
}
