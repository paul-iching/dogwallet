package ui

import (
	"context"
	"fmt"
	"math/big"
	"sort"
	"time"

	"dogwallet/internal/chains/btc"
	"dogwallet/internal/model"
	"dogwallet/internal/ui/pages"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/ethclient"
)

// Keys distinguish networks even when several networks use ETH for gas.
type walletNetwork struct {
	key, family, name, symbol, address string
	id                                 uint64
	decimals                           uint8
}

func (a *WalletApp) networksLocked(acc model.AccountMeta) []walletNetwork {
	var list []walletNetwork
	if acc.Addresses.ETH != "" {
		for _, cfg := range a.Chains {
			if !cfg.IsEnabled {
				continue
			}
			list = append(list, walletNetwork{fmt.Sprintf("evm_%d", cfg.ChainID), "ETH", cfg.Name, cfg.NativeSymbol, acc.Addresses.ETH, cfg.ChainID, cfg.Decimals})
		}
	}
	if addr := acc.Addresses.BTC; addr != "" {
		list = append(list, walletNetwork{"BTC", "BTC", "Bitcoin", "BTC", addr, 0, 8})
	}
	if addr := acc.Addresses.SOL; addr != "" {
		list = append(list, walletNetwork{"SOL", "SOL", "Solana", "SOL", addr, 0, 9})
	}
	return list
}

func (a *WalletApp) selectNetwork(key string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.Unlocked || a.SendState.Submitting {
		return
	}
	a.GlobalToast = ""
	a.selectNetworkLocked(key)
}

func (a *WalletApp) selectNetworkLocked(key string) {
	if key != "" {
		found := false
		for _, n := range a.networksLocked(a.ActiveAccount) {
			if n.key != key {
				continue
			}
			found = true
			if n.family == "ETH" {
				a.ActiveChainID = n.id
			}
			a.ReceiveChain = n.family
			a.ChartSymbol = n.symbol
			a.ContactsState.NewChain = n.family
			a.ContactsState.NewAddress = ""
			a.cancelPreviewLocked()
			a.SendState = SendFormState{Chain: n.family}
			break
		}
		if !found {
			return
		}
	}
	a.btcPickerOpen = false
	a.networkKey = key
	a.Page = "dashboard"
	if key != "" {
		a.Page = "network"
	}
	a.homeTab = pages.Positions
}

func (a *WalletApp) portfolioLocked() pages.Portfolio {
	p := pages.Portfolio{Sync: a.stats.status, Hidden: a.Prefs.HideBalance, Refreshing: a.refreshing, Tab: a.homeTab, Stale: a.quotesStaleLocked()}
	if !a.balanceTime.IsZero() {
		p.Updated = a.balanceTime.Format("15:04")
	}
	if a.stats.syncing {
		p.Sync = "正在同步近期交易…"
	}
	for _, n := range a.networksLocked(a.ActiveAccount) {
		if a.networkKey != "" && n.key != a.networkKey {
			continue
		}
		bal, ok := a.NativeBal[n.key]
		price := a.Prices[n.symbol]
		if !n.hasQuote() || p.Stale {
			price.USD = 0
		}
		if n.key == a.networkKey && price.USD > 0 {
			for _, pt := range a.Chart7D[n.symbol] {
				p.Chart = append(p.Chart, pt.PriceUSD)
			}
		}
		name := n.name
		if n.family == "BTC" {
			if f, ok := a.ActiveAccount.Bitcoin.Find(n.address); ok {
				name = "BTC · " + f.Name()
			}
		}
		p.Assets = append(p.Assets, pages.Asset{Muted: a.networkKey == "" && a.assets.prefs.Hidden[n.key], Key: n.key, Network: name, Symbol: n.symbol, Loaded: ok, HasChange: price.HasChange, Balance: bal, Price: price.USD, Change: price.Change24hPct})
		if a.networkKey != "" {
			p.Network = name
			p.Address = n.address
		}
	}
	sort.SliceStable(p.Assets, func(i, j int) bool {
		return a.assets.prefs.Pinned[p.Assets[i].Key] && !a.assets.prefs.Pinned[p.Assets[j].Key]
	})
	for _, tx := range a.HistoryView.Recent(50) {
		if !tx.MatchesBitcoinAddress(a.ActiveAccount.Addresses.BTC) {
			continue
		}
		key := tx.NetworkKey()
		if a.networkKey != "" && key != a.networkKey {
			continue
		}
		if tx.Status == pages.TxStatusPending {
			p.Pending++
		}
		if tx.Direction == "in" && tx.Status == pages.TxStatusConfirmed {
			p.Received++
		} else if p.Tab == pages.Receipts {
			continue
		}
		if len(p.Recent) < 3 {
			p.Recent = append(p.Recent, tx)
		}
	}
	return p
}

func (a *WalletApp) queryBalance(ctx context.Context, n walletNetwork) (float64, error) {
	var raw big.Int
	switch n.family {
	case "SOL":
		v, err := a.solSvc.GetBalance(ctx, n.address)
		if err != nil {
			return 0, err
		}
		raw.SetUint64(v)
	default:
		err := a.rpcPool.Execute(n.key, func(url string) error {
			cli, err := ethclient.DialContext(ctx, url)
			if err != nil {
				return err
			}
			defer cli.Close()
			id, err := cli.ChainID(ctx)
			if err != nil {
				return err
			}
			if !id.IsUint64() || id.Uint64() != n.id {
				return fmt.Errorf("RPC ChainID 不匹配")
			}
			bal, err := cli.BalanceAt(ctx, common.HexToAddress(n.address), nil)
			if err != nil {
				return err
			}
			raw.Set(bal)
			return nil
		})
		if err != nil {
			return 0, err
		}
	}
	divisor := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(n.decimals)), nil)
	value, _ := new(big.Rat).SetFrac(&raw, divisor).Float64()
	return value, nil
}

// Call with mu held. Publish individual results so a slow node doesn't block other networks.
func (a *WalletApp) refreshBalancesAsync(acc model.AccountMeta) {
	if a.cancelBalances != nil {
		a.cancelBalances()
	}
	a.balanceSeq++
	if a.rpcPool == nil {
		a.refreshing = false
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	a.cancelBalances = cancel
	seq := a.balanceSeq
	networks := a.networksLocked(acc)
	remaining := len(networks)
	a.refreshing = remaining > 0
	if remaining == 0 {
		cancel()
		return
	}
	slots := make(chan struct{}, 6)
	for _, n := range networks {
		go func() {
			slots <- struct{}{}
			var value float64
			var balances map[string]btc.AddressBalance
			var err error
			if n.family == "BTC" {
				balances, value, err = a.bitcoinBalances(ctx, acc)
			} else {
				value, err = a.queryBalance(ctx, n)
			}
			<-slots
			a.mu.Lock()
			if seq != a.balanceSeq || !a.Unlocked || acc.ID != a.ActiveAccount.ID || acc.Addresses.BTC != a.ActiveAccount.Addresses.BTC {
				a.mu.Unlock()
				return
			}
			if n.family == "BTC" {
				a.btcBalances = balances
			}
			if err == nil {
				a.NativeBal[n.key] = value
			} else {
				delete(a.NativeBal, n.key)
			}
			remaining--
			a.refreshing = remaining > 0
			if !a.refreshing {
				a.balanceTime = time.Now()
				a.markLocked()
				cancel()
			}
			a.mu.Unlock()
			a.triggerRender()
		}()
	}
}

// Custom networks may reuse a familiar ticker for a different asset.
func (n walletNetwork) hasQuote() bool {
	switch n.key {
	case "BTC", "SOL":
		return n.symbol == n.key
	case "evm_1", "evm_8453", "evm_42161":
		return n.symbol == "ETH" && n.decimals == 18
	}
	return false
}
func (a *WalletApp) quotesStaleLocked() bool {
	return !a.quoteTime.IsZero() && time.Since(a.quoteTime) > max(3*time.Minute, 2*a.marketRefreshInterval)
}
