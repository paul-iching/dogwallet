package ui

import (
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"time"

	"dogwallet/internal/holdings"
	"dogwallet/internal/model"
	c "dogwallet/internal/ui/components"

	native "github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/theme"
)

type review struct {
	contract, nativeSymbol                                                   string
	decimals                                                                 uint8
	account, chain, source, address, display, raw, network, warning, contact string
	chainID                                                                  uint64
}

func unit(chain string) (string, int) {
	switch chain {
	case "BTC":
		return "sat", 8
	case "SOL":
		return "lamports", 9
	default:
		return "Wei", 18
	}
}
func parseTransfer(s string, chain string) (string, error) {
	_, precision := unit(chain)
	return parseUnits(s, chain, precision)
}
func parseUnits(s, chain string, precision int) (string, error) {
	whole, frac, _ := strings.Cut(strings.TrimSpace(s), ".")
	if whole == "" || len(whole) > 78 || len(frac) > precision || strings.Trim(whole+frac, "0123456789") != "" {
		return "", fmt.Errorf("请输入正数，最多 %d 位小数", precision)
	}
	n, ok := new(big.Int).SetString(whole+frac+strings.Repeat("0", precision-len(frac)), 10)
	if !ok || n.Sign() <= 0 || n.BitLen() > 256 || chain == "SOL" && !n.IsUint64() || chain == "BTC" && (!n.IsInt64() || n.Int64() > 2100000000000000) {
		return "", fmt.Errorf("金额为零或超出范围")
	}
	return n.String(), nil
}

func (a *WalletApp) networkLocked(chain string) (string, string) {
	if chain == "BTC" {
		return "Bitcoin 主网", "BTC"
	}
	if chain == "SOL" {
		return "Solana", "SOL"
	}
	for _, cfg := range a.Chains {
		if cfg.ChainID == a.ActiveChainID {
			return cfg.Name, cfg.NativeSymbol
		}
	}
	return fmt.Sprintf("EVM #%d", a.ActiveChainID), "ETH"
}
func (a *WalletApp) renderSendPage(ctx *native.Context, acc model.AccountMeta) {
	st := &a.SendState
	a.mu.Lock()
	q, checking := st.quote, st.checking
	busy, msg, r := st.Submitting, st.ErrorMsg, st.review
	id := a.ActiveChainID
	contacts := a.ContactsState.Items
	network, symbol := a.networkLocked(st.Chain)
	nativeSymbol := symbol
	var selected walletNetwork
	for _, n := range a.networksLocked(acc) {
		if n.family == st.Chain && (n.family != "ETH" || n.id == id) {
			selected = n
			break
		}
	}
	bal, loaded := a.NativeBal[selected.key]
	if st.Chain == "BTC" {
		balance, ok := a.btcBalances[selected.address]
		bal, loaded = float64(balance.Confirmed)/1e8, ok
	}
	hidden := a.Prefs.HideBalance
	a.mu.Unlock()
	u, precision := unit(st.Chain)
	if st.TokenContract != "" {
		symbol = st.AssetSymbol
		precision = int(st.TokenDecimals)
		u = "代币最小单位"
	}
	if busy {
		c.Heading(ctx, "正在处理交易…")
		c.Caption(ctx, "请等待广播结果，避免重复付款。")
		return
	}
	back := func() {
		a.mu.Lock()
		st.PasswordInput = ""
		st.ErrorMsg = ""
		if st.review != nil {
			a.cancelPreviewLocked()
			st.acknowledged = false
			st.review = nil
			st.checking = false
			st.quote = nil
			a.mu.Unlock()
			return
		}
		a.mu.Unlock()
		a.returnHome()
	}
	if r != nil {
		c.Header(ctx, a.loc.T("send.review"), back)
		valid := q != nil && time.Now().Before(q.expires)
		t := theme.TokensOf(ctx)
		c.Card(ctx, func() {
			c.Line(ctx, func() {
				c.Tag(ctx, r.network, t.Primary)
				c.Space(ctx)
				c.Caption(ctx, acc.Name)
			})
			c.Caption(ctx, "转出数量")
			if len(r.display) > 18 {
				c.Heading(ctx, r.display)
			} else {
				c.Balance(ctx, r.display)
			}
			c.Caption(ctx, r.raw+" "+u)
			if r.chain == "BTC" {
				if f, ok := acc.Bitcoin.Find(r.source); ok {
					c.Label(ctx, "付款与找零 · "+f.Name())
					c.CodeBlock(ctx, r.source)
				}
			}
			c.Divider(ctx)
			c.Line(ctx, func() {
				c.Label(ctx, a.loc.T("send.to"))
				c.Space(ctx)
				if r.contact != "" {
					c.Tag(ctx, "地址簿", t.Primary)
				} else {
					c.Tag(ctx, "未保存的地址", t.Warning)
				}
			})
			if r.contact != "" {
				c.Text(ctx, r.contact)
			}
			c.CodeBlock(ctx, r.address)
			if r.contract != "" {
				c.Label(ctx, fmt.Sprintf("代币合约 / Mint  ·  精度 %d", r.decimals))
				c.CodeBlock(ctx, r.contract)
			}
		})
		if valid {
			c.Card(ctx, func() {
				c.Line(ctx, func() {
					c.Heading(ctx, "支出预览")
					c.Space(ctx)
					c.Tag(ctx, fmt.Sprintf("预检剩余 %d 秒", max(1, int(time.Until(q.expires).Seconds())+1)), t.Primary)
				})
				c.Label(ctx, q.summary)
				fee, total := costs(r, q)
				c.Text(ctx, fee)
				if total != "" {
					c.Label(ctx, total)
				}
				if r.chain == "ETH" {
					c.Caption(ctx, fmt.Sprintf("Nonce %d · Gas 上限 %d · 不含额外 L1 费用", q.nonce, q.gas))
				}
			})
		}
		if checking {
			c.Caption(ctx, "正在模拟交易并核对费用…")
			return
		}
		if msg != "" {
			c.Alert(ctx, msg)
		}
		if q == nil || !time.Now().Before(q.expires) {
			if q != nil {
				st.PasswordInput = ""
				c.Caption(ctx, "预检已过期，请重新模拟")
			}
			c.Primary(ctx, "重新模拟", func() { a.simulateReview(r, acc) })
			return
		}
		ctx.After(min(time.Second, time.Until(q.expires)))
		if r.contact != "" {
			c.Note(ctx, "地址簿仅供参考，请独立核对完整地址和网络。")
		}
		if r.warning != "" {
			c.Alert(ctx, r.warning)
		}
		if q.contractRecipient {
			c.Alert(ctx, "收款方是智能合约，请确认合约能够接收该资产。")
		}
		if r.contact == "" && r.contract == "" {
			c.Note(ctx, "此地址未保存在地址簿。请逐位核对收款地址，并确认收款方支持所选网络。")
		}
		if r.contract != "" {
			c.Note(ctx, "代币名称可能重名。请核对合约地址，模拟结果无法保证实际到账数量。")
		}
		if !st.acknowledged {
			c.Primary(ctx, "我已核对网络、地址和风险", func() { st.acknowledged = true })
			return
		}
		c.PasswordInput(ctx, a.loc.T("wallet.pwd_placeholder"), &st.PasswordInput)
		c.Primary(ctx, a.loc.T("send.confirm"), func() {
			if st.PasswordInput == "" {
				st.ErrorMsg = a.loc.T("wallet.pwd_placeholder")
				return
			}
			a.executeSendAsync(ctx, acc)
		})
		return
	}
	c.Header(ctx, a.loc.T("nav.send"), back)
	if st.TokenContract == "" {
		if a.transferNetworks(ctx, acc, st.Chain, true) {
			return
		}
	} else {
		c.Caption(ctx, "合约 / Mint")
		c.CodeBlock(ctx, st.TokenContract)
	}
	if st.Chain == "ETH" {
		network += fmt.Sprintf(" · ID %d", id)
	}
	c.Card(ctx, func() {
		c.Section(ctx, network, "转出账户 · "+acc.Name)
		if st.Chain == "BTC" {
			c.Caption(ctx, "仅使用所选地址的已确认余额，找零退回原地址。")
		}
		if st.TokenContract == "" && !hidden && loaded {
			label := "参考余额  "
			if st.Chain == "BTC" {
				label = "已确认可用  "
			}
			c.Caption(ctx, label+strconv.FormatFloat(bal, 'f', -1, 64)+" "+symbol)
		}
		c.Divider(ctx)
		c.Input(ctx, a.loc.T("send.to"), &st.RecipientInput)
		if len(contacts) > 0 {
			label := "从地址簿选择"
			if st.picker {
				label = "收起地址簿"
			}
			c.Button(ctx, label, func() { st.picker = !st.picker })
			if st.picker {
				found := false
				for _, rec := range contacts {
					if rec.Chain != st.Chain || (rec.ChainID != 0 && rec.ChainID != id) {
						continue
					}
					found = true
					row := native.ButtonBase(ctx).FillWidth().Padding(8).Radius(10).Cursor(native.CursorPointer)
					row.Children(func() {
						native.Column(ctx).FillWidth().Gap(5).Children(func() { c.Label(ctx, rec.Label); c.Caption(ctx, rec.Address) })
					})
					if row.Clicked() {
						st.RecipientInput = rec.Address
						st.picker = false
						st.ErrorMsg = ""
						ctx.Invalidate()
					}
				}
				if !found {
					c.Caption(ctx, "当前网络暂无联系人")
				}
			}
		}
		c.Input(ctx, a.loc.T("send.amount")+" · "+symbol, &st.AmountInput)
		if raw, err := parseUnits(st.AmountInput, st.Chain, precision); err == nil {
			c.Caption(ctx, raw+" "+u)
		}
	})
	if selected.key == "" || (selected.family == "ETH" && selected.decimals != 18) {
		c.Alert(ctx, "当前账户缺少此网络地址，或网络精度暂不支持。")
		return
	}
	if msg != "" {
		c.Alert(ctx, msg)
	}
	c.Primary(ctx, a.loc.T("send.review"), func() {
		raw, err := parseUnits(st.AmountInput, st.Chain, precision)
		if err != nil {
			st.ErrorMsg = err.Error()
			return
		}
		addr := strings.TrimSpace(st.RecipientInput)
		rep, err := a.cacheDB.InspectRecipientBeforeSend(st.Chain, selected.id, addr)
		if err != nil {
			st.ErrorMsg = err.Error()
			return
		}
		if rep.CrossChainAlert != "" {
			st.ErrorMsg = rep.CrossChainAlert
			return
		}
		addr = rep.NormalizedAddress
		r := &review{source: selected.address, nativeSymbol: nativeSymbol, contract: st.TokenContract, decimals: uint8(precision), account: acc.ID, chain: st.Chain, chainID: selected.id, network: network, address: addr, display: strings.TrimSpace(st.AmountInput) + " " + symbol, raw: raw, warning: rep.AddressWarning}
		if rep.MatchedContact != nil {
			r.contact = rep.MatchedContact.Label
		}
		owner := selected.address
		_, ownBitcoin := acc.Bitcoin.Find(addr)

		if owner == addr || st.Chain == "BTC" && ownBitcoin || st.Chain == "ETH" && strings.EqualFold(owner, addr) {
			r.warning = strings.TrimSpace(r.warning + " 收款地址是当前账户，仍会支付网络费。")
		}
		a.mu.Lock()
		if !a.Unlocked || a.Page != "send" || a.ActiveAccount.ID != acc.ID || !a.reviewNetworkMatchesLocked(r) || r.chain == "BTC" && r.source != a.ActiveAccount.Addresses.BTC {
			a.mu.Unlock()
			return
		}
		st.review = r
		st.ErrorMsg = ""
		a.mu.Unlock()
		a.simulateReview(r, acc)
	})
}

// costs keeps fee and transfer units distinct when the asset is a token.
func costs(r *review, q *simulation) (string, string) {
	var fee *big.Int
	_, digits := unit(r.chain)
	label := "网络费"
	switch {
	case r.chain == "ETH" && q.cap != nil:
		fee = new(big.Int).Mul(new(big.Int).SetUint64(q.gas), q.cap)
		label = "Gas 费用上限"
	case r.chain == "SOL" && q.plan != nil:
		fee = new(big.Int).SetUint64(q.plan.Fee)
	case r.chain == "BTC" && q.selection != nil:
		fee = big.NewInt(q.selection.FeeSats)
	default:
		return label + "  " + q.fee, ""
	}
	money := func(n *big.Int) string { return holdings.FormatUnits(n, uint8(digits)) + " " + r.nativeSymbol }
	line := label + "  " + money(fee)
	amount, ok := new(big.Int).SetString(r.raw, 10)
	if !ok || r.contract != "" {
		return line, ""
	}
	return line, "数量 + " + label + "  " + money(new(big.Int).Add(amount, fee))
}

// transferNetworks shows only families the account can use, then the actual EVM chain.
func (a *WalletApp) transferNetworks(ctx *native.Context, acc model.AccountMeta, chain string, send bool) bool {
	a.mu.Lock()
	available := a.networksLocked(acc)
	id := a.ActiveChainID
	a.mu.Unlock()
	changed := false
	choose := func(ch string, newID uint64) {
		if ch == chain && newID == id {
			return
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		if !a.Unlocked || a.ActiveAccount.ID != acc.ID || a.SendState.Submitting {
			return
		}
		if a.networkKey != "" {
			for _, n := range available {
				if n.family == ch && (ch != "ETH" || n.id == newID) {
					a.networkKey = n.key
					a.ChartSymbol = n.symbol
					break
				}
			}
		}
		a.ActiveChainID = newID
		a.ReceiveChain = ch
		a.GlobalToast = ""
		if send {
			a.SendState = SendFormState{Chain: ch}
		}
		changed = true
	}
	var evms []walletNetwork
	c.Line(ctx, func() {
		for _, n := range available {
			if n.family == "ETH" {
				evms = append(evms, n)
				if len(evms) > 1 {
					continue
				}
			}
			c.Segment(ctx, n.family, n.family == chain, func() { choose(n.family, id) })
		}
	})
	if chain == "ETH" && len(evms) > 1 {
		for start := 0; start < len(evms); start += 3 {
			c.Line(ctx, func() {
				for _, n := range evms[start:min(start+3, len(evms))] {
					label := n.name
					if n.id == 42161 && label == "Arbitrum One" {
						label = "Arbitrum"
					}
					c.Option(ctx, label, n.id == id, func() { choose("ETH", n.id) })
				}
			})
		}
	}
	if chain == "BTC" && !changed {
		return a.bitcoinPicker(ctx, acc)
	}
	return changed
}

func (a *WalletApp) reviewNetworkMatchesLocked(r *review) bool {
	if r == nil || a.SendState.Chain != r.chain {
		return false
	}
	switch r.chain {
	case "ETH":
		return r.chainID == a.ActiveChainID
	case "BTC", "SOL":
		return r.chainID == 0
	default:
		return false
	}
}
