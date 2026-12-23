package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"dogwallet/internal/bitcoin"
	"dogwallet/internal/chains/btc"
	"dogwallet/internal/chains/evm"
	"dogwallet/internal/chains/sol"
	"dogwallet/internal/infra"
	"dogwallet/internal/model"
	"dogwallet/internal/ui/components"
	"dogwallet/internal/ui/i18n"
	"dogwallet/internal/ui/pages"
	"dogwallet/internal/ui/theme"
	"dogwallet/internal/vault"
	"dogwallet/internal/wc"

	mygo "github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/lucide"
)

type SendFormState struct {
	picker, acknowledged bool
	quote                *simulation
	checking             bool
	review               *review
	Chain                string
	AssetSymbol          string
	TokenContract        string
	TokenDecimals        uint8
	IsToken2022          bool
	GasTier              string
	RecipientInput       string
	AmountInput          string
	FeeRateSatVB         string
	PasswordInput        string
	GuardAlert           string
	GuardWarning         string
	MatchedLabel         string
	PreviewSummary       string
	Submitting           bool
	ErrorMsg             string
}

type NetworksPageState struct {
	adding        bool
	NameInput     string
	RPCInput      string
	SymbolInput   string
	ExplorerInput string
	IsOPStack     bool
	Probing       bool
	StatusMsg     string
}

type ContactsPageState struct {
	editID, editMemo string
	adding           bool
	query            string
	NewLabel         string
	NewChain         string
	NewAddress       string
	NewMemo          string
	Items            []infra.ContactRecord
	StatusMsg        string
}

type WalletConnectPageState struct {
	URIInput        string
	ActiveSessions  []wc.SessionMeta
	PendingProposal *wc.ProposalEvent
	PendingSignReq  *wc.SignRequestEvent
	SignPassword    string
	StatusMsg       string
}

type WalletApp struct {
	frameMu        sync.Mutex
	stats          insights
	quoteTime      time.Time
	networkKey     string
	assets         assetState
	assetSeq       uint64
	homeTab        pages.HomeTab
	balanceTime    time.Time
	cancelBalances context.CancelFunc
	cancelPreview  context.CancelFunc
	refreshing     bool
	balanceSeq     uint64
	mu             sync.Mutex
	vaultMgr       *vault.Manager
	cacheDB        *infra.CacheDB
	rpcPool        *infra.RPCPool
	priceSvc       *infra.PriceService
	tracker        *infra.TxTracker
	evmSvc         *evm.Service
	solSvc         *sol.Service
	btcCli         *btc.MempoolClient
	wcClient       *wc.Client
	themeMgr       *theme.Manager
	loc            *i18n.Localizer
	Page           string
	Unlocked       bool
	Accounts       []model.AccountMeta
	ActiveAccount  model.AccountMeta
	Chains         []model.ChainConfig
	ActiveChainID  uint64
	Prefs          pages.UserPreferences
	Prices         map[string]infra.CoinPrice
	Chart7D        map[string][]infra.PriceChartPoint
	btcDefault     bitcoin.Format
	btcPickerOpen  bool
	btcBalances    map[string]btc.AddressBalance
	NativeBal      map[string]float64

	ChartSymbol                              string
	LastActivity                             atomic.Int64
	GlobalToast                              string
	UnlockPwd                                string
	accountName, accountQuery, accountOrigin string
	ReceiveChain                             string
	CreateState                              pages.CreateWalletState
	ImportState                              pages.ImportWalletState
	SecurityState                            pages.SecurityPageState
	SendState                                SendFormState
	NetworksState                            NetworksPageState
	ContactsState                            ContactsPageState
	WCState                                  WalletConnectPageState
	HistoryView                              *pages.HistoryView
	marketRefreshInterval                    time.Duration
	requestRenderFn                          func()
}

type AppDeps struct {
	VaultMgr              *vault.Manager
	CacheDB               *infra.CacheDB
	RPCPool               *infra.RPCPool
	PriceSvc              *infra.PriceService
	Tracker               *infra.TxTracker
	EvmSvc                *evm.Service
	SolSvc                *sol.Service
	BtcCli                *btc.MempoolClient
	WCClient              *wc.Client
	History               *pages.HistoryView
	DefaultPrefs          *pages.UserPreferences
	MarketRefreshInterval time.Duration
	RenderHook            func()
}

func NewWalletApp(d AppDeps) *WalletApp {
	var prefs pages.UserPreferences
	if d.DefaultPrefs != nil {
		prefs = pages.LoadUserPreferencesWithDefaults(d.CacheDB, *d.DefaultPrefs)
	} else {
		prefs = pages.LoadUserPreferences(d.CacheDB)
	}
	refreshInterval := d.MarketRefreshInterval
	if refreshInterval <= 0 {
		refreshInterval = 60 * time.Second
	}
	chains, _ := d.CacheDB.LoadAllChains()
	initialPage := "welcome"
	if d.VaultMgr.HasWallet() {
		initialPage = "unlock"
	}
	app := &WalletApp{
		vaultMgr: d.VaultMgr, cacheDB: d.CacheDB, rpcPool: d.RPCPool, priceSvc: d.PriceSvc,
		tracker: d.Tracker, evmSvc: d.EvmSvc, solSvc: d.SolSvc, btcCli: d.BtcCli, wcClient: d.WCClient,
		themeMgr: theme.NewManager(prefs.Theme), loc: i18n.NewLocalizer(prefs.Language),
		Page: initialPage, Chains: chains, ActiveChainID: 1, Prefs: prefs,
		Prices: make(map[string]infra.CoinPrice), Chart7D: make(map[string][]infra.PriceChartPoint),
		NativeBal: make(map[string]float64), ChartSymbol: "ETH", ReceiveChain: "ETH",
		HistoryView: d.History, marketRefreshInterval: refreshInterval, requestRenderFn: d.RenderHook,
		ImportState:   pages.ImportWalletState{Mode: "mnemonic", Chain: "ETH"},
		SendState:     SendFormState{Chain: "ETH", AssetSymbol: "NATIVE", GasTier: "standard", FeeRateSatVB: "20"},
		NetworksState: NetworksPageState{SymbolInput: "ETH"},
		ContactsState: ContactsPageState{NewChain: "ETH"},
	}
	if d.History != nil {
		d.History.Tracker = d.Tracker
	}
	app.LastActivity.Store(time.Now().Unix())

	go app.autoLockWatcher()
	go app.marketDataLoop()
	go app.activityLoop()
	return app
}

func (a *WalletApp) busyForRequestLocked() bool {
	return !a.Unlocked || a.Page == "security" || a.Page == "send" || a.Page == "accounts" || a.Page == "add-account" ||
		a.WCState.PendingProposal != nil || a.WCState.PendingSignReq != nil
}

func (a *WalletApp) OnWCProposal(ev wc.ProposalEvent) {
	a.mu.Lock()
	if a.busyForRequestLocked() {
		a.mu.Unlock()
		if a.wcClient != nil {
			_ = a.wcClient.RejectSessionRequest(ev.PairingTopic, ev.ID, "Wallet busy or locked")
		}
		return
	}
	ec := ev
	a.WCState.PendingProposal = &ec
	a.mu.Unlock()
	a.triggerRender()
}

func (a *WalletApp) OnWCSignRequest(ev wc.SignRequestEvent) {
	a.mu.Lock()
	if a.busyForRequestLocked() {
		a.mu.Unlock()
		if a.wcClient != nil {
			_ = a.wcClient.RejectSessionRequest(ev.SessionTopic, ev.RequestID, "Wallet busy or locked")
		}
		return
	}
	ec := ev
	a.WCState.PendingSignReq = &ec
	a.WCState.SignPassword = ""
	a.mu.Unlock()
	a.triggerRender()
}

func (a *WalletApp) OnTxStatusUpdated(ev infra.TxUpdateEvent) {
	a.mu.Lock()
	if !a.Unlocked || ev.AccountID != a.ActiveAccount.ID || (ev.Chain == "BTC" && !a.HistoryView.HasHash(ev.Hash)) {
		a.mu.Unlock()
		return
	}
	a.HistoryView.OnTransactionStatusUpdated(ev)
	a.GlobalToast = ev.Message
	if ev.NewStatus == infra.StatusConfirmed {
		a.refreshBalancesAsync(a.ActiveAccount)
	}
	a.mu.Unlock()
	a.triggerRender()
}

func (a *WalletApp) triggerRender() {
	if a.requestRenderFn != nil {
		a.requestRenderFn()
	}
}

func (a *WalletApp) marketDataLoop() {
	refresh := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		if prices, err := a.priceSvc.GetMultiplePrices(ctx, []string{"ETH", "BTC", "SOL"}); err == nil {
			a.mu.Lock()
			a.Prices = prices
			a.quoteTime = time.Now()
			a.markLocked()

			a.mu.Unlock()
		}
		a.mu.Lock()
		sym := a.ChartSymbol
		a.mu.Unlock()
		if pts, err := a.priceSvc.Get7DayChart(ctx, sym); err == nil {
			a.mu.Lock()
			a.Chart7D[sym] = pts
			a.mu.Unlock()
		}
		a.triggerRender()
	}
	refresh()
	for range time.NewTicker(a.marketRefreshInterval).C {
		refresh()
	}
}

func (a *WalletApp) Lock() {
	a.mu.Lock()
	a.Unlocked = false
	a.btcDefault = bitcoin.Native
	a.btcPickerOpen = false
	a.cancelPreviewLocked()
	a.btcBalances = nil
	a.ActiveAccount = model.AccountMeta{}
	a.ActiveChainID = 0
	a.refreshing = false
	a.Accounts = nil
	a.resetAssetsLocked()
	a.resetInsightsLocked()
	a.UnlockPwd = ""
	if a.cancelBalances != nil {
		a.cancelBalances()
	}
	a.balanceSeq++
	a.networkKey = ""
	a.homeTab = pages.Positions
	a.balanceTime = time.Time{}
	a.NativeBal = make(map[string]float64)
	a.SecurityState = pages.SecurityPageState{}
	a.SendState = SendFormState{}
	a.CreateState = pages.CreateWalletState{}
	a.clearAccountInputsLocked()
	a.GlobalToast = ""
	a.WCState = WalletConnectPageState{}
	a.ContactsState = ContactsPageState{}
	if a.HistoryView != nil {
		a.HistoryView.SetTransactions(nil)
	}
	a.Page = "unlock"
	if a.vaultMgr != nil && !a.vaultMgr.HasWallet() {
		a.Page = "welcome"
	}
	a.mu.Unlock()
	a.triggerRender()
}

func historyItems(records []infra.TransactionRecord) []pages.HistoryTxItem {
	items := make([]pages.HistoryTxItem, 0, len(records))
	for _, r := range records {
		var prevIns []btc.PrevUTXO
		if r.PrevInputsJSON != "" {
			_ = json.Unmarshal([]byte(r.PrevInputsJSON), &prevIns)
		}
		items = append(items, pages.HistoryTxItem{
			Hash: r.Hash, Chain: r.Chain, ChainID: r.ChainID, Direction: r.Direction,
			FromAddress: r.FromAddress, ToAddress: r.ToAddress, AmountDisplay: r.AmountDisplay, FeeDisplay: r.FeeDisplay,
			Status: pages.TxStatus(r.Status), Timestamp: r.CreatedAt, Nonce: r.Nonce,
			RawTxHex: r.RawTxHex, PrevInputs: prevIns, CanRBF: r.CanRBF,
		})
	}
	return items
}

func (a *WalletApp) loadAccountDataLocked(acc model.AccountMeta) {
	a.cancelPreviewLocked()
	a.SendState = SendFormState{}
	a.SecurityState = pages.SecurityPageState{}
	a.WCState = WalletConnectPageState{}
	acc = a.restoreBitcoinDefaultLocked(acc)
	a.ActiveAccount = acc
	a.ActiveChainID = 0
	a.clearAccountInputsLocked()
	a.btcBalances = nil
	a.loadAssetsLocked()
	a.resetInsightsLocked()
	a.networkKey = ""
	a.homeTab = pages.Positions
	a.Page = "dashboard"
	a.ReceiveChain = "ETH"
	if acc.Addresses.ETH == "" {
		a.ReceiveChain = "BTC"
		if acc.Addresses.BTC == "" {
			a.ReceiveChain = "SOL"
		}
	}
	for _, n := range a.networksLocked(acc) {
		if n.family == "ETH" {
			a.ActiveChainID = n.id
			break
		}
	}
	a.ChartSymbol = a.ReceiveChain
	a.balanceTime = time.Time{}
	a.NativeBal = make(map[string]float64)
	a.reloadScopedHistoryLocked()
	a.ContactsState = ContactsPageState{NewChain: a.ReceiveChain}
	if a.cacheDB != nil {
		a.ContactsState.Items, _ = a.cacheDB.ListContacts("", "")
	}
	if a.wcClient != nil {
		a.WCState.ActiveSessions = a.wcClient.ListActiveSessions()
	}
	a.refreshBalancesAsync(acc)
	a.syncLocked()
}

// Expire idle sessions even when a hidden window is not rendering.
func (a *WalletApp) autoLockWatcher() {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		a.frameMu.Lock()
		a.checkIdle()
		a.frameMu.Unlock()
	}
}

func (a *WalletApp) checkIdle() {
	a.mu.Lock()
	sensitive, minutes := a.Unlocked || a.Page == "create" || a.Page == "import", a.Prefs.AutoLockMinutes
	a.mu.Unlock()
	last := a.LastActivity.Load()
	if sensitive && minutes > 0 && last > 0 && time.Now().Unix()-last >= int64(minutes)*60 {
		a.Lock()
	}
}

func (a *WalletApp) Render(ctx *mygo.Context) {
	a.frameMu.Lock()
	defer a.frameMu.Unlock()
	// Check before accepting input on the first frame after sleep.
	a.checkIdle()
	root := mygo.Column(ctx).Fill()
	if root.PressedInside() || len(ctx.KeysDown()) > 0 {
		a.LastActivity.Store(time.Now().Unix())
	}
	pal := a.themeMgr.Current()
	components.ApplyTheme(ctx, components.ThemeConfig{
		Background: pal.Background, Surface: pal.Surface, SurfaceAlt: pal.SurfaceAlt, Border: pal.Border,
		Primary: pal.Primary, PrimaryFg: pal.PrimaryFg, TextMain: pal.TextMain, TextMuted: pal.TextMuted,
		Success: pal.Success, Warning: pal.Warning, Danger: pal.Danger,
	})

	a.mu.Lock()
	current := a.Page
	scrollKey := current
	if current == "security" {
		scrollKey += ":" + string(a.SecurityState.Section)
	}
	if current == "send" && a.SendState.review != nil {
		scrollKey = "review"
	}
	showTools := false
	switch current {
	case "dashboard", "network", "assets", "performance", "contacts", "wc", "settings", "security", "networks", "history", "receive":
		showTools = a.Unlocked
	}
	prop, req, acc := a.WCState.PendingProposal, a.WCState.PendingSignReq, a.ActiveAccount
	reviewing := a.Unlocked && a.wcClient != nil && (prop != nil || req != nil)
	if reviewing {
		showTools = false
		scrollKey = "wc-review"
	}
	a.mu.Unlock()
	root.Background(mygo.RGBA(pal.Background.R, pal.Background.G, pal.Background.B, 1)).Children(func() {
		mygo.Scroll(ctx.Key(scrollKey)).FillWidth().Basis(0).Grow(1).MinHeight(0).Padding(16).Gap(12).Children(func() {
			if reviewing {
				a.renderRequest(ctx, acc, prop, req)
			} else {
				a.renderPage(ctx)
			}
		})
		if showTools {
			mygo.Column(ctx).FillWidth().Padding(6, 12).Background(mygo.RGBA(pal.Surface.R, pal.Surface.G, pal.Surface.B, 1)).Children(func() {
				pages.RenderTools(ctx, a.loc, current, func(page string) {
					if current == page {
						if page == "security" {
							a.SecurityState.Open(pages.SecurityHome)
							ctx.Invalidate()
						}
						return
					}
					if page == "lock_now" {
						a.Lock()
						return
					}
					a.setPage(page)
				})
			})
		}
	})
}

func (a *WalletApp) renderPage(ctx *mygo.Context) {
	a.mu.Lock()
	page := a.Page
	var accounts []model.AccountMeta
	if page == "accounts" {
		accounts = append(accounts, a.Accounts...)
	}
	activeAcc := a.ActiveAccount
	toast := a.GlobalToast
	unlocked := a.Unlocked
	receiveNet, _ := a.networkLocked(a.ReceiveChain)
	if a.ReceiveChain == "ETH" {
		receiveNet += fmt.Sprintf(" · ID %d", a.ActiveChainID)
	}
	var portfolio pages.Portfolio
	if page == "dashboard" || page == "network" {
		portfolio = a.portfolioLocked()
	}
	selectedKey := a.networkKey
	scope := "全部网络"
	if f, ok := activeAcc.Bitcoin.Find(activeAcc.Addresses.BTC); ok {
		scope += " · BTC " + f.Name()
	}
	if selectedKey != "" {
		for _, n := range a.networksLocked(activeAcc) {
			if n.key == selectedKey {
				scope = n.name
				if n.family == "BTC" {
					if f, ok := activeAcc.Bitcoin.Find(n.address); ok {
						scope += " · " + f.Name()
					}
				}
			}
		}
	}
	hideBal := a.Prefs.HideBalance

	a.mu.Unlock()

	if toast != "" && (unlocked || page == "unlock") {
		components.Alert(ctx, toast)
	}

	switch page {
	case "welcome":
		components.Card(ctx, func() {
			components.Brand(ctx)
			components.Heading(ctx, a.loc.T("home.welcome"))
			components.Caption(ctx, a.loc.T("home.intro"))
			components.Primary(ctx, a.loc.T("wallet.create"), func() {
				if err := a.CreateState.InitNew(); err == nil {
					a.setPage("create")
				}
			})
			components.Line(ctx, func() { components.Segment(ctx, a.loc.T("wallet.import"), false, func() { a.setPage("import") }) })
		})
	case "create":
		pages.RenderCreateWalletPage(ctx, &a.CreateState, a.vaultMgr, func(acc model.AccountMeta) {
			a.mu.Lock()
			a.Accounts = a.vaultMgr.GetAccounts()
			a.CreateState = pages.CreateWalletState{}
			a.Unlocked = true
			a.loadAccountDataLocked(acc)
			a.Page = "dashboard"
			a.mu.Unlock()
		}, func() { a.setPage("welcome") })
	case "import":
		pages.RenderImportWalletPage(ctx, &a.ImportState, a.vaultMgr, func(acc model.AccountMeta) {
			a.mu.Lock()
			a.Accounts = a.vaultMgr.GetAccounts()
			a.CreateState = pages.CreateWalletState{}
			a.Unlocked = true
			a.loadAccountDataLocked(acc)
			a.Page = "dashboard"
			a.mu.Unlock()
		}, func() { a.setPage("welcome") })
	case "unlock":
		components.Card(ctx, func() {
			components.Brand(ctx)
			components.Heading(ctx, a.loc.T("wallet.unlock"))
			components.PasswordInput(ctx, a.loc.T("wallet.pwd_placeholder"), &a.UnlockPwd)
			components.Primary(ctx, a.loc.T("wallet.unlock"), func() {
				if err := a.vaultMgr.VerifyPassword(a.UnlockPwd); err != nil {
					a.mu.Lock()
					a.GlobalToast = err.Error()
					a.UnlockPwd = ""
					a.mu.Unlock()
					return
				}
				a.mu.Lock()
				a.UnlockPwd = ""
				a.GlobalToast = ""
				if a.vaultMgr.NeedsUpgrade() {
					a.GlobalToast = "旧密钥库，请先验证离线备份，再前往安全中心修改密码升级。"
				}
				a.Accounts = a.vaultMgr.GetAccounts()
				if len(a.Accounts) > 0 {
					a.Unlocked = true
					a.LastActivity.Store(time.Now().Unix())
					a.loadAccountDataLocked(a.lastAccountLocked())
				} else {
					a.GlobalToast = "未找到可用账户"
				}
				a.mu.Unlock()
			})
		})
	case "accounts":
		pages.RenderAccountsPage(ctx, a.loc, accounts, activeAcc, a.ReceiveChain, &a.accountQuery, a.closeAccounts, func() { a.setPage("add-account") }, a.switchAccount)
	case "add-account":
		pages.RenderAddAccountPage(ctx, a.loc, &a.ImportState, a.vaultMgr,
			func(acc model.AccountMeta) { a.switchAccount(acc.ID) },
			func() { a.setPage("accounts") },
			func() {
				a.setPage("security")
				a.SecurityState.Open(pages.SecurityPassword)
			},
		)
	case "dashboard", "network":
		if selectedKey == "BTC" {
			portfolio.BitcoinPicker = func() bool { return a.bitcoinPicker(ctx, activeAcc) }
		}
		pages.RenderDashboardPage(
			ctx, a.loc, activeAcc, portfolio, a.selectNetwork, func(tab pages.HomeTab) { a.mu.Lock(); a.homeTab = tab; a.mu.Unlock() },
			func() {
				a.mu.Lock()
				a.Prefs.HideBalance = !a.Prefs.HideBalance
				pages.SaveUserPreferences(a.cacheDB, a.Prefs)
				a.mu.Unlock()
			},
			func() { a.mu.Lock(); a.refreshBalancesAsync(activeAcc); a.syncLocked(); a.mu.Unlock() },
			func(nextPage string) {
				if nextPage == "lock_now" {
					a.Lock()
					return
				}
				if nextPage == "send" && activeAcc.Type == model.AccountWatchOnly {
					a.mu.Lock()
					a.GlobalToast = "观察钱包为只读模式，无法发起转账"
					a.mu.Unlock()
					return
				}

				a.setPage(nextPage)
			}, func(tx pages.HistoryTxItem) { a.HistoryView.Focus(tx, a.cacheDB, activeAcc.ID); a.setPage("history") },
		)
	case "send":
		a.renderSendPage(ctx, activeAcc)
	case "receive":
		pages.RenderReceivePage(ctx, a.loc, activeAcc, a.ReceiveChain, receiveNet, func() bool { return a.transferNetworks(ctx, activeAcc, a.ReceiveChain, false) }, func(addr string) {
			ctx.WriteClipboardThen(addr, func(err error) {
				a.mu.Lock()
				if a.Page == "receive" && a.ActiveAccount.ID == activeAcc.ID && (a.ReceiveChain != "BTC" || a.ActiveAccount.Addresses.BTC == addr) {
					a.GlobalToast = a.loc.T("receive.done")
					if err != nil {
						a.GlobalToast = err.Error()
					}
				}
				a.mu.Unlock()
				a.triggerRender()
			})
		}, func() { a.returnHome() })
	case "history":
		choose := func() bool {
			if selectedKey == "BTC" || selectedKey == "" {
				return a.bitcoinPicker(ctx, activeAcc)
			}
			return false
		}
		a.HistoryView.Render(ctx, a.cacheDB, activeAcc, hideBal, selectedKey, scope, func() { a.returnHome() }, func(offset int) ([]pages.HistoryTxItem, bool, error) {
			records, err := a.cacheDB.ListTransactionsForBitcoinAddress(activeAcc.ID, activeAcc.Addresses.BTC, 51, offset)
			return historyItems(records[:min(len(records), 50)]), len(records) > 50, err
		}, choose)
	case "performance":
		a.renderPerformance(ctx)
	case "assets":
		a.renderAssets(ctx)
	case "contacts":
		a.renderContactsPage(ctx)
	case "wc":
		a.renderWalletConnectPage(ctx, activeAcc)
	case "networks":
		a.renderNetworksPage(ctx)
	case "security":
		pages.RenderSecurityPage(ctx, &a.SecurityState, a.vaultMgr, activeAcc, a.loc, a.Prefs.AutoLockMinutes, a.setAutoLock, a.returnHome, a.Lock)
	case "settings":
		pages.RenderSettingsPage(ctx, a.cacheDB, a.themeMgr, a.loc, &a.Prefs, func() { a.returnHome() })
		components.Line(ctx, func() {
			components.Action(ctx, lucide.Cable(), a.loc.T("nav.wc"), false, true, func() { a.setPage("wc") })
			components.Action(ctx, lucide.LockKeyhole(), a.loc.T("wallet.lock_now"), false, true, a.Lock)
		})
		components.Card(ctx, func() {
			components.Heading(ctx, a.loc.T("settings.auto_lock"))
			pages.AutoLockOptions(ctx, a.Prefs.AutoLockMinutes, a.setAutoLock)
		})
		components.Card(ctx, func() {
			components.Line(ctx, func() {
				mygo.Column(ctx).Basis(0).Grow(1).Gap(6).Children(func() { components.Input(ctx, "账户名称", &a.accountName) })
				components.Button(ctx, "保存名称", func() {
					a.mu.Lock()
					defer a.mu.Unlock()
					if !a.Unlocked || a.ActiveAccount.ID != activeAcc.ID {
						return
					}
					if err := a.vaultMgr.RenameAccount(activeAcc.ID, a.accountName); err != nil {
						a.GlobalToast = err.Error()
						return
					}
					a.Accounts = a.vaultMgr.GetAccounts()
					for _, acc := range a.Accounts {
						if acc.ID == activeAcc.ID {
							a.ActiveAccount.Name = acc.Name
							a.accountName = acc.Name
						}
					}
					a.GlobalToast = "账户名称已保存"
				})
			})
			components.Line(ctx, func() {
				components.Action(ctx, lucide.UsersRound(), a.loc.T("accounts.switch"), false, true, func() { a.setPage("accounts") })
			})
		})
		if _, ok := activeAcc.Bitcoin.Find(activeAcc.Addresses.BTC); ok && activeAcc.Type != model.AccountWatchOnly {
			components.Card(ctx, func() { components.Heading(ctx, "Bitcoin 默认地址"); a.bitcoinPicker(ctx, activeAcc) })
		}

	}

}

func (a *WalletApp) setAutoLock(minutes int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.Prefs.AutoLockMinutes = minutes
	pages.SaveUserPreferences(a.cacheDB, a.Prefs)
}

func (a *WalletApp) setPage(p string) {
	a.mu.Lock()
	a.btcPickerOpen = false
	if p == "dashboard" && a.Page != "accounts" {
		a.networkKey = ""
		a.homeTab = pages.Positions
	}
	if p == "accounts" && a.Page != "add-account" {
		a.accountOrigin = a.Page
		// Only the UI copy uses the preferred address. The vault keeps its native address.
		for i, acc := range a.Accounts {
			if acc.ID != a.ActiveAccount.ID {
				a.Accounts[i], _ = a.preferredBitcoinLocked(acc)
			}
		}
	}
	if a.Page == "add-account" || a.Page == "import" {
		a.ImportState = pages.ImportWalletState{Mode: "mnemonic", Chain: "ETH"}
	}
	if p == "add-account" {
		a.ImportState = pages.ImportWalletState{Mode: "private_key", Chain: a.ReceiveChain}
	} else if p != "accounts" {
		a.accountQuery, a.accountOrigin = "", ""
	}
	if p == "settings" {
		a.accountName = a.ActiveAccount.Name
	}
	if p == "security" {
		a.SecurityState = pages.SecurityPageState{Chain: a.ReceiveChain}
	}
	if (p == "send" || p == "receive") && a.networkKey != "" {
		for _, n := range a.networksLocked(a.ActiveAccount) {
			if n.key == a.networkKey {
				a.ReceiveChain = n.family
			}
		}
	}
	if p == "send" && !a.SendState.Submitting {
		a.cancelPreviewLocked()
		a.SendState = SendFormState{Chain: a.ReceiveChain}
	}
	if a.Page == "history" {
		a.HistoryView.ResetFilter()
	}
	if a.Page == "wc" {
		a.WCState.URIInput = ""
	}
	if a.Page == "send" && p != "send" && !a.SendState.Submitting {
		a.cancelPreviewLocked()
		a.SendState = SendFormState{}
	}
	if a.Page == "security" {
		a.SecurityState = pages.SecurityPageState{}
	}
	if a.Page == "create" {
		a.CreateState = pages.CreateWalletState{}
	}

	a.GlobalToast = ""
	if a.Page == "assets" {
		if a.assets.cancel != nil {
			a.assets.cancel()
		}
		a.assetSeq++
		a.assets.busy = false
	}
	a.Page = p
	if p == "performance" {
		a.loadPerformanceLocked(7)
	}
	if p == "assets" {
		a.assets.query, a.assets.contract, a.assets.showHidden = "", "", false
		a.scanLocked(false)
	}
	a.mu.Unlock()
}

func (a *WalletApp) returnHome() {
	a.mu.Lock()
	selected := a.networkKey != ""
	a.mu.Unlock()
	if selected {
		a.setPage("network")
	} else {
		a.setPage("dashboard")
	}
}

func (a *WalletApp) renderNetworksPage(ctx *mygo.Context) {
	components.Container(ctx, func() {
		components.Header(ctx, a.loc.T("portfolio.choose"), a.returnHome)
		a.mu.Lock()
		list := a.networksLocked(a.ActiveAccount)
		selected := a.networkKey
		msg := a.NetworksState.StatusMsg
		probing := a.NetworksState.Probing
		a.mu.Unlock()
		components.Line(ctx, func() {
			components.Option(ctx, a.loc.T("portfolio.all"), selected == "", func() { a.selectNetwork("") })
		})
		components.Card(ctx, func() {
			for _, n := range list {
				components.Line(ctx, func() {
					components.Coin(ctx, n.symbol, pages.AssetColor(n.key))
					label := n.name
					if n.family == "ETH" {
						label += fmt.Sprintf(" · %d", n.id)
					}
					if n.key == selected {
						label = "✓ " + label
					}
					components.Option(ctx, label, n.key == selected, func() { a.selectNetwork(n.key) })
				})
			}
		})
		if !a.NetworksState.adding && !probing {
			components.Button(ctx, "＋ "+a.loc.T("portfolio.custom"), func() { a.NetworksState.adding = true })
			if msg != "" {
				components.Alert(ctx, msg)
			}
			return
		}
		components.Line(ctx, func() {
			components.Heading(ctx, a.loc.T("portfolio.custom"))
			components.Space(ctx)
			components.Button(ctx, "收起", func() { a.NetworksState.adding = false })
		})
		components.Note(ctx, "使用可信的 RPC 地址。保存前会核对链 ID。")
		if msg != "" {
			components.Alert(ctx, msg)
		}
		if probing {
			components.Caption(ctx, "正在探测 RPC…")
			return
		}
		components.Card(ctx, func() {
			components.Input(ctx, "网络名称", &a.NetworksState.NameInput)
			components.Input(ctx, "HTTPS RPC URL", &a.NetworksState.RPCInput)
			components.Input(ctx, "原生代币符号", &a.NetworksState.SymbolInput)
			components.Primary(ctx, "探测并保存网络", func() {
				a.mu.Lock()
				if a.NetworksState.Probing {
					a.mu.Unlock()
					return
				}
				a.NetworksState.Probing = true
				a.mu.Unlock()
				name, rpcURL, sym, exp, isOP := a.NetworksState.NameInput, a.NetworksState.RPCInput, a.NetworksState.SymbolInput, a.NetworksState.ExplorerInput, a.NetworksState.IsOPStack
				go func() {
					defer func() {
						a.mu.Lock()
						a.NetworksState.Probing = false
						a.mu.Unlock()
						a.triggerRender()
					}()
					cctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
					defer cancel()
					cfg, err := a.evmSvc.AddCustomChain(cctx, name, rpcURL, sym, exp, isOP)
					if err != nil {
						a.mu.Lock()
						a.NetworksState.StatusMsg = err.Error()
						a.mu.Unlock()
						return
					}
					a.mu.Lock()
					a.Chains, _ = a.cacheDB.LoadAllChains()

					if a.Unlocked {
						a.refreshBalancesAsync(a.ActiveAccount)
					}
					a.NetworksState.StatusMsg = fmt.Sprintf("已添加 %s (ChainID: %d)", cfg.Name, cfg.ChainID)
					a.mu.Unlock()
				}()
			})
		})
	})
}
func (a *WalletApp) executeSendAsync(uiCtx *mygo.Context, acc model.AccountMeta) {
	a.mu.Lock()
	if a.SendState.Submitting || !a.Unlocked {
		a.mu.Unlock()
		return
	}
	r := a.SendState.review
	if r == nil || !a.reviewNetworkMatchesLocked(r) || r.account != a.ActiveAccount.ID || acc.ID != r.account || r.chain == "BTC" && (r.source != a.ActiveAccount.Addresses.BTC || r.source != acc.Addresses.BTC) {
		a.SendState.PasswordInput = ""
		a.SendState.review = nil
		a.SendState.ErrorMsg = "账户或网络已变更，请重新复核"
		a.mu.Unlock()
		return
	}
	q := a.SendState.quote
	if a.Page != "send" || acc.Type == model.AccountWatchOnly || q == nil || !time.Now().Before(q.expires) || !a.SendState.acknowledged {
		a.SendState.PasswordInput = ""
		a.SendState.ErrorMsg = "需重新预检"
		a.mu.Unlock()
		return
	}
	pwd := a.SendState.PasswordInput
	a.SendState.PasswordInput = ""
	a.SendState.Submitting = true
	a.SendState.ErrorMsg = ""
	chain, chainID := r.chain, r.chainID
	toAddr := r.address
	amtStr := r.raw
	a.mu.Unlock()

	go func() {
		var sendErr error
		defer func() {
			a.mu.Lock()
			if a.SendState.review != r || a.SendState.quote != q {
				a.mu.Unlock()
				return
			}
			a.SendState.Submitting = false
			if sendErr != nil {
				a.SendState.ErrorMsg = sendErr.Error()
				a.SendState.quote = nil
			}
			a.mu.Unlock()
			a.triggerRender()
		}()
		amount, ok := new(big.Int).SetString(amtStr, 10)
		if !ok || amount.Sign() <= 0 || amount.BitLen() > 256 {
			sendErr = fmt.Errorf("转账金额必须为正整数（最小单位）")
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		record := infra.TransactionRecord{AccountID: acc.ID, Chain: chain, ChainID: chainID, Direction: "out", ToAddress: toAddr, AmountDisplay: r.display, Status: string(infra.StatusPending), CreatedAt: time.Now().Unix()}
		if r.contract != "" {
			record.AmountDisplay += " · " + r.contract
		}
		record.FeeDisplay = q.fee
		persisted := false
		persist := func(hash string) error {
			a.mu.Lock()
			defer a.mu.Unlock()
			valid := ctx.Err() == nil && a.Page == "send" && a.Unlocked && a.ActiveAccount.ID == r.account && (r.chain != "BTC" || r.source == a.ActiveAccount.Addresses.BTC) && a.SendState.review == r && a.SendState.quote == q && a.SendState.acknowledged && a.SendState.Submitting && a.reviewNetworkMatchesLocked(r) && time.Now().Before(q.expires)
			if !valid {
				return fmt.Errorf("复核已失效，未广播")
			}
			record.Hash = hash
			if err := a.cacheDB.UpsertTransaction(record); err != nil {
				return fmt.Errorf("保存待确认交易失败，未广播: %w", err)
			}
			persisted = true
			return nil
		}
		if chain == "BTC" {
			// Fetch and validate public data before opening the private key.
			format, owned := acc.Bitcoin.Find(r.source)
			sel := q.selection
			if !owned || sel == nil || len(sel.Selected) == 0 || format == bitcoin.Legacy && !q.legacyVerified {
				sendErr = fmt.Errorf("BTC 复核数据不完整，请重新预检")
				return
			}
			utxos, err := a.btcCli.GetAddressUTXOs(ctx, r.source, true)
			if err != nil {
				sendErr = err
				return
			}
			available := make(map[btc.UTXO]bool, len(utxos))
			for _, u := range utxos {
				available[u] = true
			}
			for _, u := range sel.Selected {
				if !available[u] {
					sendErr = fmt.Errorf("选币结果已失效，请重新模拟")
					return
				}
			}
			a.mu.Lock()
			valid := a.Unlocked && a.Page == "send" && a.SendState.review == r && a.SendState.quote == q && a.ActiveAccount.ID == acc.ID && a.ActiveAccount.Addresses.BTC == r.source && time.Now().Before(q.expires)
			a.mu.Unlock()
			if !valid {
				sendErr = fmt.Errorf("复核已失效，请重新模拟")
				return
			}
		}
		sendErr = a.vaultMgr.WithAddressSecret(acc.ID, chain, pwd, r.source, func(secret []byte) error {
			switch chain {
			case "ETH":
				record.FromAddress = acc.Addresses.ETH
				target, value := toAddr, amount
				if r.contract != "" {
					target, value = r.contract, new(big.Int)
				}
				_, err := a.evmSvc.SignAndSendETH(ctx, chainID, string(secret), target, value, q.tip, q.cap, q.data, func(hash string, nonce, gasLimit uint64) error {
					if !q.nonceChecked || nonce != q.nonce {
						return fmt.Errorf("账户交易序号已变化，请重新预检")
					}
					if gasLimit > q.gas {
						return fmt.Errorf("Gas 需求已超出复核上限，请重新模拟")
					}
					record.Nonce = nonce
					return persist(hash)
				})
				return err
			case "BTC":
				if !amount.IsInt64() || amount.Int64() > 21_000_000*100_000_000 {
					return fmt.Errorf("BTC 金额超出范围")
				}
				record.ChainID = 0
				record.FromAddress = acc.Addresses.BTC
				sats := amount.Int64()
				sel := q.selection
				format, owned := acc.Bitcoin.Find(r.source)
				if !owned {
					return fmt.Errorf("付款地址与账户不匹配")
				}
				rawHex, err := btc.BuildAndSign(format, string(secret), toAddr, acc.Addresses.BTC, sats, sel)
				if err != nil {
					return err
				}
				hash, err := btc.TransactionID(rawHex)
				if err != nil {
					return err
				}
				// Persist the txid, never a rebroadcastable signed payload.
				record.FeeDisplay = fmt.Sprintf("%d sat", sel.FeeSats)
				if err := persist(hash); err != nil {
					return err
				}
				actualHash, err := a.btcCli.BroadcastTx(ctx, rawHex)
				if err == nil && actualHash != hash {
					return fmt.Errorf("节点返回的交易哈希不匹配")
				}
				return err
			case "SOL":
				if !amount.IsUint64() {
					return fmt.Errorf("SOL 金额超出范围")
				}
				record.ChainID = 0
				record.FromAddress = acc.Addresses.SOL
				_, err := a.solSvc.Submit(ctx, q.plan, string(secret), persist)
				return err
			default:
				return fmt.Errorf("不支持该网络")
			}
		})
		if !persisted {
			return
		}
		a.mu.Lock()
		if a.Unlocked && a.ActiveAccount.ID == acc.ID {
			item := pages.HistoryTxItem{FromAddress: record.FromAddress, Hash: record.Hash, Chain: record.Chain, ChainID: record.ChainID, Direction: record.Direction, ToAddress: record.ToAddress, AmountDisplay: record.AmountDisplay, FeeDisplay: record.FeeDisplay, Status: pages.TxStatus(record.Status), Timestamp: record.CreatedAt, Nonce: record.Nonce, RawTxHex: record.RawTxHex}
			if item.MatchesBitcoinAddress(a.ActiveAccount.Addresses.BTC) {
				a.HistoryView.AddTransaction(item)
			}
			if sendErr != nil {
				a.GlobalToast = "广播结果未知，请先在交易记录中核对状态，避免重复付款。"
			} else {
				a.GlobalToast = "已提交至 " + r.network + "，等待链上确认。"
			}
			if a.SendState.review == r && a.SendState.quote == q {
				a.SendState = SendFormState{Chain: chain}
				if a.Page == "send" {
					if a.networkKey != "" && a.networkKey != item.NetworkKey() {
						a.networkKey = ""
					}
					a.Page = "history"
				}
			}
		}
		a.mu.Unlock()
		a.tracker.Track(infra.TrackedTx{AccountID: record.AccountID, Hash: record.Hash, Chain: record.Chain, ChainID: record.ChainID, FromAddress: record.FromAddress, Nonce: record.Nonce, CreatedAt: record.CreatedAt})
	}()
}

func (a *WalletApp) renderContactsPage(ctx *mygo.Context) {
	st := &a.ContactsState
	components.Header(ctx, a.loc.T("nav.contacts"), a.returnHome)
	components.Line(ctx, func() {
		components.Heading(ctx, fmt.Sprintf("联系人 · %d", len(st.Items)))
		components.Space(ctx)
		label := "新增联系人"
		if st.adding {
			label = "取消"
		}
		components.Button(ctx, label, func() {
			st.editID, st.editMemo = "", ""
			st.adding = !st.adding
			st.NewLabel, st.NewAddress, st.NewMemo, st.StatusMsg = "", "", "", ""
		})
	})
	if st.StatusMsg != "" {
		components.Alert(ctx, st.StatusMsg)
	}
	if st.adding {
		components.Card(ctx, func() {
			components.Label(ctx, "收款网络")
			components.Networks(ctx, st.NewChain, func(ch string) {
				if ch != st.NewChain {
					st.NewChain = ch
					st.NewAddress = ""
					st.StatusMsg = ""
				}
			})
			var chainID uint64
			if st.NewChain == "ETH" {
				chainID = a.ActiveChainID
				components.Caption(ctx, fmt.Sprintf("限定当前 EVM 网络 · ID %d", chainID))
			}
			components.Input(ctx, "联系人名称", &st.NewLabel)
			components.Input(ctx, "钱包地址", &st.NewAddress)
			components.Input(ctx, "本地备注（选填）", &st.NewMemo)
			if st.NewChain == "ETH" {
				components.Caption(ctx, "保存同一 ETH 地址会更新原网络限制。")
			}
			components.Caption(ctx, "备注仅保存在本机，请勿填写密钥。")
			components.Primary(ctx, "保存联系人", func() {
				_, warning, err := a.cacheDB.UpsertContact(infra.ContactRecord{Label: st.NewLabel, Chain: st.NewChain, ChainID: chainID, Address: st.NewAddress, Memo: st.NewMemo})
				if err != nil {
					st.StatusMsg = err.Error()
					return
				}
				st.Items, _ = a.cacheDB.ListContacts("", "")
				st.NewLabel, st.NewAddress, st.NewMemo, st.query = "", "", "", ""
				st.StatusMsg = strings.TrimSpace("联系人已保存 " + warning)
				st.adding = false
			})
		})
	}
	if len(st.Items) == 0 {
		if !st.adding {
			components.Note(ctx, "保存常用收款地址后，可以在发送页按网络选择联系人。")
		}
		return
	}
	components.Search(ctx, "搜索姓名、地址或备注", &st.query)
	count := 0
	for _, rec := range st.Items {
		if !strings.Contains(strings.ToLower(rec.Label+" "+rec.Address+" "+rec.Memo), strings.ToLower(strings.TrimSpace(st.query))) {
			continue
		}
		count++
		components.Card(ctx, func() {
			components.Line(ctx, func() {
				components.Badge(ctx, rec.Chain)
				mygo.Column(ctx).MinWidth(0).Grow(1).Children(func() {
					components.Heading(ctx, rec.Label)
					if rec.Chain == "ETH" && rec.ChainID != 0 {
						components.Caption(ctx, fmt.Sprintf("网络 ID %d", rec.ChainID))
					}
				})
				if !st.adding && st.editID != rec.ID {
					components.Button(ctx, "编辑备注", func() { st.editID, st.editMemo, st.StatusMsg = rec.ID, rec.Memo, "" })
				}
			})
			if rec.ID != "" && st.editID == rec.ID {
				components.Input(ctx, "本地备注", &st.editMemo)
				components.Line(ctx, func() {
					components.Button(ctx, "取消", func() { st.editID, st.editMemo = "", "" })
					components.Option(ctx, "保存备注", true, func() {
						updated := rec
						updated.Memo = st.editMemo
						if _, _, err := a.cacheDB.UpsertContact(updated); err != nil {
							st.StatusMsg = err.Error()
							return
						}
						st.editID, st.editMemo = "", ""
						st.Items, _ = a.cacheDB.ListContacts("", "")
						st.StatusMsg = "备注已保存"
					})
				})
			} else if rec.Memo != "" {
				components.Caption(ctx, rec.Memo)
			}
			components.CodeBlock(ctx, rec.Address)
		})
	}
	if count == 0 {
		components.Caption(ctx, "未找到匹配的联系人")
	}
}

func (a *WalletApp) renderWalletConnectPage(ctx *mygo.Context, acc model.AccountMeta) {
	components.Container(ctx, func() {
		components.Header(ctx, a.loc.T("nav.wc"), func() { a.setPage("settings") })
		if a.wcClient == nil {
			components.Note(ctx, "WalletConnect 尚未配置，暂时无法连接应用。")
			return
		}
		components.Card(ctx, func() {
			components.Heading(ctx, acc.Name)
			components.Note(ctx, "仅在本次运行中连接，重启后需重新配对。请勿分享配对链接。")
			components.PasswordInput(ctx, "WalletConnect v2 URI", &a.WCState.URIInput)
			components.Primary(ctx, "连接 DApp", func() {
				err := a.wcClient.Pair(a.WCState.URIInput)
				a.WCState.URIInput = ""
				a.WCState.StatusMsg = "等待应用发起授权请求"
				if err != nil {
					a.WCState.StatusMsg = "连接失败，请检查配对链接和网络"
				}
			})
			if a.WCState.StatusMsg != "" {
				components.Caption(ctx, a.WCState.StatusMsg)
			}
		})
		sessions := a.wcClient.ListActiveSessions()
		components.Heading(ctx, fmt.Sprintf("已连接的应用 · %d", len(sessions)))
		for _, session := range sessions {
			components.Card(ctx, func() {
				components.Heading(ctx, session.PeerName)
				components.Caption(ctx, session.PeerURL)
				components.Button(ctx, "断开连接", func() {
					_ = a.wcClient.DisconnectSession(session.Topic)
					if a.cacheDB != nil && a.cacheDB.DeleteWCSession(session.Topic) != nil {
						a.WCState.StatusMsg = "已断开连接，但旧缓存清理失败"
						return
					}
					a.WCState.StatusMsg = "已在本机断开连接"
				})
			})
		}
	})
}
