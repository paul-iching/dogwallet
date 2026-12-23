package ui

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"dogwallet/internal/income"
	"dogwallet/internal/infra"
	c "dogwallet/internal/ui/components"
	"dogwallet/internal/ui/pages"

	"github.com/egoist/mygo/ui"
)

type insights struct {
	cancel     context.CancelFunc
	generation uint64
	syncing    bool
	status     string
	days       int
	points     []infra.Point
}

func (a *WalletApp) resetInsightsLocked() {
	if a.stats.cancel != nil {
		a.stats.cancel()
	}
	a.stats = insights{generation: a.stats.generation + 1, days: 7}
}

func (a *WalletApp) activityLoop() {
	ticker := time.NewTicker(time.Minute)
	for range ticker.C {
		a.mu.Lock()
		if a.Unlocked {
			if !a.refreshing {
				a.refreshBalancesAsync(a.ActiveAccount)
			}
			a.syncLocked()
		}
		a.mu.Unlock()
	}
}

func (a *WalletApp) syncLocked() {
	if !a.Unlocked || a.stats.syncing || a.rpcPool == nil || a.cacheDB == nil {
		return
	}
	id := a.ActiveAccount.ID
	btcAddress := a.ActiveAccount.Addresses.BTC
	networks := a.networksLocked(a.ActiveAccount)
	pool := a.rpcPool.ReadPool()
	var jobs []income.Network
	for _, n := range networks {
		jobs = append(jobs, income.Network{Family: n.family, Key: n.key, Address: n.address, Symbol: n.symbol, ID: n.id, Decimals: n.decimals, Contracts: append([]string(nil), a.assets.prefs.Contracts[n.key]...)})
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	a.stats.cancel = cancel
	a.stats.syncing = true
	gen := a.stats.generation
	go func() {
		defer cancel()
		type result struct {
			failed string
			added  int
		}
		results := make(chan result, len(jobs))
		var wg sync.WaitGroup
		slots := make(chan struct{}, 5)
		for _, job := range jobs {
			wg.Add(1)
			go func() {
				defer wg.Done()
				slots <- struct{}{}
				defer func() { <-slots }()
				key := "sync:v1:" + id + ":" + job.Key
				cursor, _ := a.cacheDB.Get(key)
				last, _ := strconv.ParseUint(cursor, 10, 64)
				var inserts []infra.Deposit
				var activity []infra.TransactionRecord
				var next uint64
				var err error
				if job.Family == "BTC" {
					activity, err = income.ScanBitcoinActivity(ctx, pool, id, job.Address)
				} else {
					var rows []income.Receipt
					rows, next, err = income.Scan(ctx, pool, job, last)
					for _, r := range rows {
						inserts = append(inserts, infra.Deposit{Asset: r.Asset, TransactionRecord: infra.TransactionRecord{AccountID: id, Chain: job.Family, ChainID: job.ID, Hash: r.Hash, ToAddress: job.Address, FromAddress: r.From, AmountDisplay: r.Amount, CreatedAt: r.Time}})
					}
				}
				a.mu.Lock()
				defer a.mu.Unlock()
				if a.stats.generation != gen || !a.Unlocked || a.ActiveAccount.ID != id || a.ActiveAccount.Addresses.BTC != btcAddress {
					return
				}
				res := result{}
				var saveErr error
				if len(activity) > 0 && err == nil {
					res.added, saveErr = a.cacheDB.SaveBitcoinActivity(id, job.Address, activity)
				} else if len(inserts) > 0 {
					res.added, saveErr = a.cacheDB.SaveDeposits(inserts)
				}
				if err != nil || saveErr != nil {
					res.failed = job.Key
				} else if next > last {
					a.cacheDB.Set(key, strconv.FormatUint(next, 10), 3650*24*time.Hour)
				}
				results <- res
			}()
		}
		wg.Wait()
		close(results)
		a.mu.Lock()
		if a.stats.generation != gen || !a.Unlocked || a.ActiveAccount.ID != id || a.ActiveAccount.Addresses.BTC != btcAddress {
			a.mu.Unlock()
			return
		}
		a.stats.syncing = false
		added := 0
		var failed []string
		for res := range results {
			added += res.added
			if res.failed != "" {
				failed = append(failed, res.failed)
			}
		}
		if added > 0 {
			e := a.HistoryView.Refresh(func(size int) ([]pages.HistoryTxItem, error) {
				txs, err := a.cacheDB.ListTransactionsForBitcoinAddress(id, btcAddress, size, 0)
				return historyItems(txs), err
			})
			if e != nil {
				failed = append(failed, "本地历史")
			}
		}
		a.stats.status = fmt.Sprintf("%s · 更新 %d 条记录", time.Now().Format("15:04"), added)
		if len(failed) > 0 {
			sort.Strings(failed)
			a.stats.status += " · 未完整同步 " + strings.Join(failed, "、")
		}
		a.mu.Unlock()
		a.triggerRender()
	}()
}

func (a *WalletApp) markLocked() {
	if !a.Unlocked || a.cacheDB == nil || a.refreshing || a.quoteTime.IsZero() || a.quotesStaleLocked() {
		return
	}
	m := infra.Mark{Time: time.Now().Unix(), Items: map[string]infra.Holding{}}
	for _, n := range a.networksLocked(a.ActiveAccount) {
		bal, ok := a.NativeBal[n.key]
		price := a.Prices[n.symbol].USD
		if !n.hasQuote() {
			continue
		}
		if !ok || price <= 0 {
			return
		}
		key := n.key
		if n.family == "BTC" {
			key = bitcoinMarkKey(n.address)
		}
		m.Items[key] = infra.Holding{Balance: bal, Price: price}
	}
	if e := a.cacheDB.SaveMark(a.ActiveAccount.ID, m); e != nil {
		a.GlobalToast = "资产快照保存失败"
		return
	}
	if a.Page == "performance" {
		a.loadPerformanceLocked(a.stats.days)
	}
}

func (a *WalletApp) loadPerformanceLocked(days int) {
	a.stats.days = days
	a.stats.points = nil
	if a.cacheDB == nil {
		return
	}
	marks, e := a.cacheDB.Marks(a.ActiveAccount.ID, days)
	if e != nil {
		a.GlobalToast = "无法加载历史快照"
		return
	}
	a.stats.points = scopedPerformance(marks, a.networkKey, a.ActiveAccount.Addresses.BTC)
}
func (a *WalletApp) renderPerformance(ctx *ui.Context) {
	a.mu.Lock()
	points, days, hidden := a.stats.points, a.stats.days, a.Prefs.HideBalance
	title := a.ActiveAccount.Name + " · 全部网络"
	for _, n := range a.networksLocked(a.ActiveAccount) {
		if n.key == a.networkKey {
			title = a.ActiveAccount.Name + " · " + n.name
		}
	}
	if a.networkKey == "BTC" || a.networkKey == "" {
		if f, ok := a.ActiveAccount.Bitcoin.Find(a.ActiveAccount.Addresses.BTC); ok {
			title += " · BTC " + f.Name()
		}
	}
	a.mu.Unlock()
	c.Header(ctx, "资产收益", a.returnHome)
	c.Caption(ctx, title)
	c.Line(ctx, func() {
		for _, d := range []int{1, 7, 30} {
			c.Segment(ctx, fmt.Sprintf("%d 天", d), days == d, func() { a.mu.Lock(); a.loadPerformanceLocked(d); a.mu.Unlock() })
		}
	})
	if hidden {
		c.Caption(ctx, "已隐藏金额，回到资产页可恢复显示。")
		return
	}
	if len(points) < 2 {
		c.Card(ctx, func() {
			c.Heading(ctx, "正在积累持仓快照")
			c.Caption(ctx, "解锁后每 5 分钟采样，余额变化时额外记录。至少需要两个完整的价格和余额样本。")
		})
		return
	}
	first, last := points[0], points[len(points)-1]
	c.Caption(ctx, time.Unix(first.Time, 0).Format("01-02 15:04")+"  —  "+time.Unix(last.Time, 0).Format("01-02 15:04"))
	for _, gain := range []bool{true, false} {
		c.Card(ctx, func() {
			label := "原生币市值 · USD"
			if gain {
				label = "估算持仓收益 · USD"
			}
			var values []float64
			for _, p := range points {
				v := p.Value
				if gain {
					v = p.Gain
				}
				values = append(values, v)
			}
			c.Caption(ctx, label)
			value := fmt.Sprintf("$%.2f", values[len(values)-1])
			if gain {
				value = fmt.Sprintf("%+.2f", last.Gain)
			}
			c.Balance(ctx, value)
			low, high := values[0], values[0]
			for _, v := range values {
				low = min(low, v)
				high = max(high, v)
			}
			c.Sparkline(ctx, fmt.Sprintf("低 %.2f   ·   高 %.2f   ·   %d 个样本", low, high, len(values)), values)
		})
	}
	c.Note(ctx, "按上次持仓量 × 价格变化累计估算，仅含有报价的 ETH、BTC、SOL。转账影响后续持仓，离线期间可能有偏差。未扣费用，不代表已实现盈亏。")
}

// Pre-upgrade "BTC" marks contain a sum across formats and cannot be
// safely reused. Combined charts require a sample of the current address;
// ETH and SOL charts can use all account samples regardless of BTC selection.
func bitcoinMarkKey(address string) string { return "BTC:" + address }
func scopedPerformance(marks []infra.Mark, network, address string) []infra.Point {
	if network == "BTC" {
		if address == "" {
			return nil
		}
		return infra.Performance(marks, bitcoinMarkKey(address))
	}
	if network != "" {
		return infra.Performance(marks, network)
	}
	var filtered []infra.Mark
	key := bitcoinMarkKey(address)
	for _, m := range marks {
		if address != "" {
			if _, ok := m.Items[key]; !ok {
				continue
			}
		}
		items := make(map[string]infra.Holding, len(m.Items))
		for k, h := range m.Items {
			if k == "BTC" || strings.HasPrefix(k, "BTC:") && k != key {
				continue
			}
			items[k] = h
		}
		filtered = append(filtered, infra.Mark{Time: m.Time, Items: items})
	}
	return infra.Performance(filtered, "")
}
