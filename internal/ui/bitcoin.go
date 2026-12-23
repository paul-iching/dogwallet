package ui

import (
	"context"
	"fmt"
	"time"

	"dogwallet/internal/bitcoin"
	"dogwallet/internal/chains/btc"
	"dogwallet/internal/model"
	c "dogwallet/internal/ui/components"

	native "github.com/egoist/mygo/ui"
)

// The vault's authenticated native address never changes. Restore the
// display preference using only addresses derived for this account.
func (a *WalletApp) restoreBitcoinDefaultLocked(acc model.AccountMeta) model.AccountMeta {
	a.btcPickerOpen = false
	acc, a.btcDefault = a.preferredBitcoinLocked(acc)
	return acc
}

func (a *WalletApp) preferredBitcoinLocked(acc model.AccountMeta) (model.AccountMeta, bitcoin.Format) {
	if acc.Type == model.AccountWatchOnly || acc.Bitcoin[bitcoin.Native] == "" {
		return acc, bitcoin.Native
	}
	format := bitcoin.Native
	if a.cacheDB != nil {
		purpose, err := a.cacheDB.BitcoinDefault(acc.ID)
		if err != nil {
			a.GlobalToast = "无法读取 BTC 默认类型，已使用 Native SegWit"
		} else {
			for i, addr := range acc.Bitcoin {
				if addr != "" && bitcoin.Format(i).Purpose() == purpose {
					format = bitcoin.Format(i)
					break
				}
			}
		}
	}
	acc.Addresses.BTC = acc.Bitcoin[format]
	return acc, format
}

func (a *WalletApp) setBitcoinDefault(id, address string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.Unlocked || id != a.ActiveAccount.ID || address != a.ActiveAccount.Addresses.BTC || a.ActiveAccount.Type == model.AccountWatchOnly || a.SendState.Submitting || a.SendState.review != nil {
		return false
	}
	f, ok := a.ActiveAccount.Bitcoin.Find(address)
	if !ok {
		return false
	}
	if a.cacheDB == nil {
		a.GlobalToast = "无法保存默认地址"
		return false
	}
	if err := a.cacheDB.SetBitcoinDefault(id, f.Purpose()); err != nil {
		a.GlobalToast = "保存默认地址失败"
		return false
	}
	a.btcDefault = f
	a.GlobalToast = "已将 " + f.Name() + " 设为默认地址类型"
	return true
}

func (a *WalletApp) selectBitcoin(id, address string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	st := &a.SendState
	if !a.Unlocked || id != a.ActiveAccount.ID || a.ActiveAccount.Type == model.AccountWatchOnly || st.Submitting || st.review != nil {
		return false
	}
	if _, ok := a.ActiveAccount.Bitcoin.Find(address); !ok || a.ActiveAccount.Addresses.BTC == address {
		return false
	}
	a.cancelPreviewLocked()
	a.ActiveAccount.Addresses.BTC = address
	a.btcPickerOpen = false
	a.GlobalToast = ""
	if st.Chain == "BTC" {
		*st = SendFormState{Chain: "BTC", RecipientInput: st.RecipientInput, AmountInput: st.AmountInput}
	}
	// Do not disclose stale holdings while the new address is loading.
	a.btcBalances = nil
	delete(a.NativeBal, "BTC")
	a.balanceTime = time.Time{}
	if a.cancelBalances != nil {
		a.cancelBalances()
	}
	a.balanceSeq++
	a.refreshing = false
	a.resetInsightsLocked()
	a.reloadScopedHistoryLocked()
	if a.rpcPool != nil && a.btcCli != nil {
		a.refreshBalancesAsync(a.ActiveAccount)
		a.syncLocked()
	}
	return true
}

func (a *WalletApp) reloadScopedHistoryLocked() {
	if a.HistoryView == nil {
		return
	}
	a.HistoryView.SetTransactions(nil)
	if a.cacheDB == nil {
		return
	}
	rows, err := a.cacheDB.ListTransactionsForBitcoinAddress(a.ActiveAccount.ID, a.ActiveAccount.Addresses.BTC, 51, 0)
	if err != nil {
		a.GlobalToast = "读取当前地址的交易记录失败"
		return
	}
	a.HistoryView.SetTransactions(historyItems(rows))
}

func (a *WalletApp) bitcoinPicker(ctx *native.Context, acc model.AccountMeta) bool {
	current, ok := acc.Bitcoin.Find(acc.Addresses.BTC)
	if !ok || acc.Type == model.AccountWatchOnly {
		return false
	}
	a.mu.Lock()
	defaultFormat := a.btcDefault
	open := a.btcPickerOpen
	a.mu.Unlock()
	changed := false
	c.Card(ctx, func() {
		c.Line(ctx, func() {
			native.Column(ctx).Basis(0).Grow(1).MinWidth(0).Gap(3).Children(func() {
				c.Caption(ctx, "BTC 当前地址类型")
				c.Label(ctx, current.Name()+" · "+current.Prefix()+"…")
				if current == defaultFormat {
					c.Caption(ctx, "默认地址")
				} else {
					c.Caption(ctx, "默认 "+defaultFormat.Name())
				}
			})
			label := "切换地址类型"
			if open {
				label = "收起类型"
			}
			c.Button(ctx, label, func() {
				a.mu.Lock()
				if a.Unlocked && a.ActiveAccount.ID == acc.ID && a.ActiveAccount.Addresses.BTC == acc.Addresses.BTC {
					a.btcPickerOpen = !a.btcPickerOpen
				}
				a.mu.Unlock()
				ctx.Invalidate()
			})
		})
		if open {
			c.BitcoinPicker(ctx, acc, acc.Addresses.BTC, func(addr string) string {
				if f, ok := acc.Bitcoin.Find(addr); ok && f == defaultFormat {
					return "默认"
				}
				return ""
			}, func(addr string) { changed = a.selectBitcoin(acc.ID, addr) })
		}
		if !changed && current != defaultFormat {
			c.Line(ctx, func() {
				c.Caption(ctx, "临时切换")
				c.Space(ctx)
				c.Button(ctx, "设为默认", func() { a.setBitcoinDefault(acc.ID, acc.Addresses.BTC); ctx.Invalidate() })
			})
		}
	})
	return changed
}

// Query only the selected (or watched) address. Other formats are deliberately
// absent from this snapshot, from totals, and from the provider's request list.
func (a *WalletApp) bitcoinBalances(ctx context.Context, acc model.AccountMeta) (map[string]btc.AddressBalance, float64, error) {
	if a.btcCli == nil {
		return nil, 0, fmt.Errorf("Bitcoin 节点未初始化")
	}
	address := acc.Addresses.BTC
	if address == "" {
		return nil, 0, fmt.Errorf("缺少 Bitcoin 地址")
	}
	if acc.Type != model.AccountWatchOnly {
		if _, ok := acc.Bitcoin.Find(address); !ok {
			return nil, 0, fmt.Errorf("BTC 地址与账户不匹配")
		}
	}
	balance, err := a.btcCli.AddressBalance(ctx, address)
	if err != nil {
		return nil, 0, err
	}
	return map[string]btc.AddressBalance{address: balance}, float64(balance.Total) / 1e8, nil
}
