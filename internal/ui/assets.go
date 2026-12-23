package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"dogwallet/internal/holdings"
	"dogwallet/internal/model"
	c "dogwallet/internal/ui/components"
	"dogwallet/internal/ui/pages"

	"github.com/egoist/mygo/ui"
	"github.com/ethereum/go-ethereum/common"
)

type assetPrefs struct {
	Hidden, Pinned map[string]bool
	Contracts      map[string][]string
}

type assetState struct {
	prefs                    assetPrefs
	tokens                   []holdings.Token
	query, contract, message string
	showHidden, busy         bool
	cancel                   context.CancelFunc
}

func (a *WalletApp) resetAssetsLocked() {
	if a.assets.cancel != nil {
		a.assets.cancel()
	}
	a.assetSeq++
	a.assets = assetState{}
}

func (a *WalletApp) loadAssetsLocked() {
	a.resetAssetsLocked()
	if a.cacheDB != nil {
		raw, _ := a.cacheDB.Get("assets:v1:" + a.ActiveAccount.ID)
		_ = json.Unmarshal([]byte(raw), &a.assets.prefs)
	}
}
func (a *WalletApp) saveAssetsLocked() {
	if a.cacheDB == nil {
		return
	}
	raw, _ := json.Marshal(a.assets.prefs)
	key := "assets:v1:" + a.ActiveAccount.ID
	a.cacheDB.Set(key, string(raw), 100*365*24*time.Hour)
	if saved, ok := a.cacheDB.Get(key); !ok || saved != string(raw) {
		a.assets.message = "未能保存资产设置"
	}
}

func (a *WalletApp) changeAsset(key string, pin bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.Unlocked || a.Page != "assets" {
		return
	}
	m := &a.assets.prefs.Hidden
	if pin {
		m = &a.assets.prefs.Pinned
	}
	if *m == nil {
		*m = map[string]bool{}
	}
	if (*m)[key] {
		delete(*m, key)
	} else {
		(*m)[key] = true
	}
	a.saveAssetsLocked()
}

// Queries are scoped to the selected account and network. Only persist a new
// contract after its chain, decimals and balance have been read successfully.
func (a *WalletApp) scanLocked(add bool) {
	st := &a.assets
	if !a.Unlocked || a.Page != "assets" || st.busy {
		return
	}
	networks := a.networksLocked(a.ActiveAccount)
	scope := a.networkKey
	input := ""
	if add {
		input = strings.TrimSpace(st.contract)
		if !strings.HasPrefix(scope, "evm_") || !common.IsHexAddress(input) || common.HexToAddress(input) == (common.Address{}) {
			st.message = "请输入有效的 ERC-20 合约地址"
			return
		}
		input = common.HexToAddress(input).Hex()
		for _, s := range st.prefs.Contracts[scope] {
			if s == input {
				st.message = "该合约已添加"
				return
			}
		}
	}
	if a.rpcPool == nil {
		st.message = "RPC 未配置"
		return
	}
	st.message = ""
	st.busy = true
	st.tokens = nil
	a.assetSeq++
	seq := a.assetSeq
	ctx, cancel := context.WithTimeout(context.Background(), 18*time.Second)
	st.cancel = cancel
	contracts := append([]string(nil), st.prefs.Contracts[scope]...)
	if add {
		contracts = append([]string{input}, contracts...)
	}
	type job struct {
		n        walletNetwork
		contract string
		extended bool
	}
	var jobs []job
	for _, n := range networks {
		if scope != "" && scope != n.key {
			continue
		}
		if n.family == "SOL" {
			jobs = append(jobs, job{n: n}, job{n: n, extended: true})
		}
		if n.family == "ETH" {
			list := st.prefs.Contracts[n.key]
			if n.key == scope {
				list = contracts
			}
			for _, s := range list {
				jobs = append(jobs, job{n: n, contract: s})
			}
		}
	}
	go func() {
		defer cancel()
		type result struct {
			tokens      []holdings.Token
			err         error
			newContract bool
		}
		results := make(chan result, len(jobs))
		work := make(chan job, len(jobs))
		for _, j := range jobs {
			work <- j
		}
		close(work)
		for i := 0; i < min(len(jobs), 4); i++ {
			go func() {
				for j := range work {
					if ctx.Err() != nil {
						results <- result{err: ctx.Err()}
						continue
					}
					if j.n.family == "SOL" {
						ts, err := holdings.Solana(ctx, a.rpcPool, j.n.address, j.extended)
						results <- result{tokens: ts, err: err}
					} else {
						t, err := holdings.ERC20(ctx, a.rpcPool, j.n.key, j.n.id, j.n.address, j.contract)
						fresh := add && j.contract == input
						if err != nil && !fresh {
							t = holdings.Token{Network: j.n.key, Contract: j.contract, Symbol: "ERC-20", Amount: "不可用"}
						}
						results <- result{[]holdings.Token{t}, err, fresh}
					}
				}
			}()
		}
		var tokens []holdings.Token
		fails, added := 0, false
		for range jobs {
			r := <-results
			if r.err != nil {
				fails++
				if r.newContract {
					continue
				}
			} else if r.newContract {
				added = true
			}
			tokens = append(tokens, r.tokens...)
		}
		a.mu.Lock()
		if seq != a.assetSeq || !a.Unlocked {
			a.mu.Unlock()
			return
		}
		st.busy = false
		st.tokens = tokens
		if fails > 0 {
			st.message = fmt.Sprintf("%d 项查询失败，余额可能不完整，请重试。", fails)
		}
		if add && !added {
			st.message = "添加失败，请核对网络、合约地址及 RPC 连接。"
		}
		if added {
			if st.prefs.Contracts == nil {
				st.prefs.Contracts = map[string][]string{}
			}
			st.prefs.Contracts[scope] = contracts
			st.contract, st.query, st.showHidden = "", "", false
			a.saveAssetsLocked()
		}
		a.mu.Unlock()
		a.triggerRender()
	}()
}

func (a *WalletApp) unwatch(key string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	network, contract, ok := strings.Cut(key, ":")
	if !ok || !strings.HasPrefix(network, "evm_") || a.Page != "assets" || a.assets.busy {
		return
	}
	st := &a.assets
	st.prefs.Contracts[network] = slices.DeleteFunc(st.prefs.Contracts[network], func(s string) bool { return s == contract })
	delete(st.prefs.Hidden, key)
	delete(st.prefs.Pinned, key)
	st.tokens = slices.DeleteFunc(st.tokens, func(t holdings.Token) bool { return t.Key() == key })
	st.message = "已停止跟踪此合约，链上资产不变。"
	a.saveAssetsLocked()
}

func (a *WalletApp) renderAssets(ctx *ui.Context) {
	a.mu.Lock()
	st := &a.assets
	scope := a.networkKey
	hide := a.Prefs.HideBalance
	canSend := a.ActiveAccount.Type != model.AccountWatchOnly
	tokens := map[string]holdings.Token{}
	type item struct {
		key, title, detail, address, amount string
		pinned                              bool
	}
	var rows []item
	names := map[string]string{}
	for _, n := range a.networksLocked(a.ActiveAccount) {
		if scope != "" && scope != n.key {
			continue
		}
		names[n.key] = n.name
		amount := "—"
		if bal, ok := a.NativeBal[n.key]; ok {
			amount = strconv.FormatFloat(bal, 'f', -1, 64)
		}
		if hide {
			amount = "••••"
		}
		rows = append(rows, item{n.key, n.symbol, n.name, "", amount, st.prefs.Pinned[n.key]})
	}
	for _, t := range st.tokens {
		tokens[t.Key()] = t
		rows = append(rows, item{t.Key(), t.Symbol, names[t.Network], t.Contract, t.Amount, st.prefs.Pinned[t.Key()]})
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].pinned != rows[j].pinned {
			return rows[i].pinned
		}
		if (rows[i].address == "") != (rows[j].address == "") {
			return rows[i].address == ""
		}
		return rows[i].key < rows[j].key
	})
	busy, msg, hidden := st.busy, st.message, st.showHidden
	filtered := rows[:0]
	query, contract, seq := st.query, st.contract, a.assetSeq
	originalQuery, originalContract := query, contract
	originalHidden := hidden
	defer func() {
		if query == originalQuery && contract == originalContract && hidden == originalHidden {
			return
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.assetSeq == seq && a.Page == "assets" {
			st.query, st.contract, st.showHidden = query, contract, hidden
		}
	}()
	q := strings.ToLower(strings.TrimSpace(query))
	for _, r := range rows {
		if st.prefs.Hidden[r.key] == hidden && strings.Contains(strings.ToLower(r.title+" "+r.detail+" "+r.address), q) {
			filtered = append(filtered, r)
		}
	}
	a.mu.Unlock()
	c.Header(ctx, "资产管理", a.returnHome)
	c.Search(ctx, "搜索网络、币种或合约地址", &query)
	c.Line(ctx, func() {
		c.Segment(ctx, "可见", !hidden, func() { hidden = false })
		c.Segment(ctx, "已隐藏", hidden, func() { hidden = true })
		if busy {
			c.Caption(ctx, "查询中…")
		} else {
			c.Button(ctx, "刷新代币", func() { a.mu.Lock(); a.scanLocked(false); a.mu.Unlock() })
		}
	})
	if msg != "" {
		c.Alert(ctx, msg)
	}
	if !hidden && strings.HasPrefix(scope, "evm_") && !busy {
		c.Card(ctx, func() {
			c.Input(ctx, names[scope]+" · ERC-20 合约地址", &contract)
			c.Button(ctx, "验证并添加", func() { a.mu.Lock(); a.scanLocked(true); a.mu.Unlock() })
		})
	} else if scope == "" && !hidden {
		c.Caption(ctx, "切换到 EVM 网络可添加 ERC-20，Solana 代币自动查询。")
	}
	if len(filtered) == 0 && !busy {
		c.Caption(ctx, "没有匹配的资产")
	}
	for _, r := range filtered {
		c.Card(ctx, func() {
			c.Line(ctx, func() {
				if r.address == "" {
					c.Coin(ctx, r.title, pages.AssetColor(r.key))
				}
				ui.Column(ctx).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(ctx, r.title).SingleLine().FontWeight(650)
					detail := r.detail
					if r.address == "" {
						detail += " · " + r.amount
					}
					ui.Text(ctx, detail).SingleLine().FontSize(13)
				})
				if !hidden {
					label := "置顶"
					if r.pinned {
						label = "取消置顶"
					}
					c.Button(ctx, label, func() { a.changeAsset(r.key, true) })
				}
				label := "隐藏"
				if hidden {
					label = "恢复"
				}
				c.Button(ctx, label, func() { a.changeAsset(r.key, false) })
			})
			if r.address != "" {
				amount := r.amount
				if hide {
					amount = "••••"
				}
				c.Text(ctx, "余额  "+amount)
				c.CodeBlock(ctx, r.address)
				if canSend && !hidden && r.amount != "不可用" && r.amount != "0" {
					t := tokens[r.key]
					c.Primary(ctx, "发送 "+t.Symbol, func() { a.startTokenSend(t) })
				}
				if strings.HasPrefix(r.key, "evm_") {
					c.Button(ctx, "停止跟踪", func() { a.unwatch(r.key) })
				}
			}
		})
	}
	c.Note(ctx, "隐藏只影响列表显示。代币未经认证，不计入总估值。")
}
