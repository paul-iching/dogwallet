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

	"dogwallet/internal/chains/btc"
	"dogwallet/internal/chains/evm"
	"dogwallet/internal/chains/sol"
	"dogwallet/internal/income"
	"dogwallet/internal/infra"
	"dogwallet/internal/model"
	"dogwallet/internal/ui/components"
	"dogwallet/internal/ui/i18n"
	"dogwallet/internal/ui/pages"
	"dogwallet/internal/ui/theme"
	"dogwallet/internal/vault"
	"dogwallet/internal/wc"
	"github.com/egoist/mygo/ui"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/ethclient"
)

type SendFormState struct {
	Chain            string
	AssetSymbol      string
	TokenContract    string
	TokenDecimals    uint8
	IsToken2022      bool
	GasTier          string
	RecipientInput   string
	AmountInput      string
	FeeRateSatVB     string
	PasswordInput    string
	GuardAlert       string
	GuardWarning     string
	MatchedLabel     string
	PreviewSummary   string
	Submitting       bool
	PreflightRunning bool
	ErrorMsg         string
}

type NetworksPageState struct {
	NameInput     string
	RPCInput      string
	SymbolInput   string
	ExplorerInput string
	IsOPStack     bool
	Probing       bool
	StatusMsg     string
}

type ContactsPageState struct {
	NewLabel   string
	NewChain   string
	NewAddress string
	NewMemo    string
	Items      []infra.ContactRecord
	StatusMsg  string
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
	mu                    sync.Mutex
	vaultMgr              *vault.Manager
	cacheDB               *infra.CacheDB
	rpcPool               *infra.RPCPool
	priceSvc              *infra.PriceService
	tracker               *infra.TxTracker
	evmSvc                *evm.Service
	solSvc                *sol.Service
	btcCli                *btc.MempoolClient
	wcClient              *wc.Client
	themeMgr              *theme.Manager
	loc                   *i18n.Localizer
	Page                  string
	Unlocked              bool
	Accounts              []model.AccountMeta
	ActiveAccount         model.AccountMeta
	Chains                []model.ChainConfig
	ActiveChainID         uint64
	Prefs                 pages.UserPreferences
	Prices                map[string]infra.CoinPrice
	Chart7D               map[string][]infra.PriceChartPoint
	NativeBal             map[string]float64
	TotalUSD              float64
	ChartSymbol           string
	LastActivity          atomic.Int64
	silentRender          atomic.Bool
	GlobalToast           string
	UnlockPwd             string
	ReceiveChain          string
	CreateState           pages.CreateWalletState
	ImportState           pages.ImportWalletState
	SecurityState         pages.SecurityPageState
	SendState             SendFormState
	NetworksState         NetworksPageState
	ContactsState         ContactsPageState
	WCState               WalletConnectPageState
	HistoryView           *pages.HistoryView
	marketRefreshInterval time.Duration
	requestRenderFn       func()
	incomeScan            *income.Scanner
	preflight             *Preflight
	dashTab               int
	accountQuery          string
	addAccount            pages.AddAccountState
	yieldVals             []float64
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
	IncomeScan            *income.Scanner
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
		incomeScan:    d.IncomeScan,
		addAccount:    pages.AddAccountState{Kind: "private_key", Chain: "ETH"},
	}
	app.LastActivity.Store(time.Now().Unix())
	go app.autoLockWatcher()
	go app.marketDataLoop()
	return app
}

func (a *WalletApp) OnWCProposal(ev wc.ProposalEvent) {
	a.mu.Lock()
	busy := busyForWalletConnect(a.Unlocked, a.Page, a.WCState.PendingProposal != nil, a.WCState.PendingSignReq != nil)
	a.mu.Unlock()
	if busy {
		if a.wcClient != nil {
			_ = a.wcClient.RejectSessionRequest(ev.PairingTopic, ev.ID, "Wallet busy or locked")
		}
		return
	}
	a.mu.Lock()
	ec := ev
	a.WCState.PendingProposal = &ec
	a.mu.Unlock()
	a.triggerRender()
}

func (a *WalletApp) OnWCSignRequest(ev wc.SignRequestEvent) {
	a.mu.Lock()
	busy := busyForWalletConnect(a.Unlocked, a.Page, a.WCState.PendingProposal != nil, a.WCState.PendingSignReq != nil)
	a.mu.Unlock()
	if busy {
		if a.wcClient != nil {
			_ = a.wcClient.RejectSessionRequest(ev.SessionTopic, ev.RequestID, "Wallet busy or locked")
		}
		return
	}
	a.mu.Lock()
	ec := ev
	a.WCState.PendingSignReq = &ec
	a.WCState.SignPassword = ""
	a.mu.Unlock()
	a.triggerRender()
}

func (a *WalletApp) OnTxStatusUpdated(ev infra.TxUpdateEvent) {
	a.mu.Lock()
	unlocked := a.Unlocked
	a.mu.Unlock()
	if !unlocked {
		return
	}
	a.HistoryView.OnTransactionStatusUpdated(ev)
	a.mu.Lock()
	a.GlobalToast = ev.Message
	a.mu.Unlock()
	a.triggerRender()
}

func (a *WalletApp) triggerRender() {
	a.silentRender.Store(true)
	if a.requestRenderFn != nil {
		a.requestRenderFn()
	}
}

func (a *WalletApp) autoLockWatcher() {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		a.mu.Lock()
		unlocked := a.Unlocked
		page := a.Page
		lockMins := a.Prefs.AutoLockMinutes
		a.mu.Unlock()
		if IdleShouldLock(unlocked, page, a.LastActivity.Load(), int64(lockMins), time.Now().Unix()) {
			a.Lock()
		}
	}
}

func (a *WalletApp) marketDataLoop() {
	refresh := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		if prices, err := a.priceSvc.GetMultiplePrices(ctx, []string{"ETH", "BTC", "SOL"}); err == nil {
			a.mu.Lock()
			a.Prices = prices
			a.recalculateTotalUSDLocked()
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
	ticker := time.NewTicker(a.marketRefreshInterval)
	defer ticker.Stop()
	for range ticker.C {
		refresh()
	}
}

func (a *WalletApp) recalculateTotalUSDLocked() {
	var sum float64
	for _, sym := range []string{"ETH", "BTC", "SOL"} {
		sum += a.NativeBal[sym] * a.Prices[sym].USD
	}
	a.TotalUSD = sum
}

func (a *WalletApp) refreshBalancesAsync(acc model.AccountMeta) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		var ethFloat, btcFloat, solFloat float64
		if acc.Addresses.ETH != "" {
			_ = a.rpcPool.Execute(fmt.Sprintf("evm_%d", a.ActiveChainID), func(rpcURL string) error {
				cli, err := ethclient.DialContext(ctx, rpcURL)
				if err != nil {
					return err
				}
				defer cli.Close()
				bal, err := cli.BalanceAt(ctx, common.HexToAddress(acc.Addresses.ETH), nil)
				if err != nil {
					return err
				}
				ethFloat, _ = new(big.Float).Quo(new(big.Float).SetInt(bal), big.NewFloat(1e18)).Float64()
				return nil
			})
		}
		if nativeBTC, err := NativeSegWitAddress(acc); err == nil {
			if utxos, err := a.btcCli.GetAddressUTXOs(ctx, nativeBTC, false); err == nil {
				var totalSats int64
				for _, u := range utxos {
					totalSats += u.ValueSats
				}
				btcFloat = float64(totalSats) / 1e8
			}
		}
		if acc.Addresses.SOL != "" {
			if lamports, err := a.solSvc.GetNativeBalance(ctx, acc.Addresses.SOL); err == nil {
				solFloat = sol.LamportsToSOL(lamports)
			}
		}
		a.mu.Lock()
		if a.ActiveAccount.ID == acc.ID {
			a.NativeBal["ETH"] = ethFloat
			a.NativeBal["BTC"] = btcFloat
			a.NativeBal["SOL"] = solFloat
			a.recalculateTotalUSDLocked()
		}
		a.mu.Unlock()
		a.triggerRender()
	}()
}

func (a *WalletApp) Lock() {
	a.mu.Lock()
	a.Unlocked = false
	a.clearSensitiveLocked()
	a.Page = "unlock"
	if a.vaultMgr != nil && !a.vaultMgr.HasWallet() {
		a.Page = "welcome"
	}
	a.mu.Unlock()
	a.triggerRender()
}

func (a *WalletApp) loadAccountDataLocked(acc model.AccountMeta) {
	a.preflight = nil
	a.SendState = SendFormState{Chain: "ETH", AssetSymbol: "NATIVE", GasTier: "standard", FeeRateSatVB: "20"}
	a.SecurityState = pages.SecurityPageState{}
	a.WCState.SignPassword = ""
	a.WCState.URIInput = ""
	a.clearAccountInputsLocked()
	a.ActiveAccount = acc
	a.NativeBal = make(map[string]float64)
	if records, err := a.cacheDB.ListTransactionsByAccount(acc.ID, 50, 0); err == nil {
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
		a.HistoryView.Txs = items
	}
	a.ContactsState.Items, _ = a.cacheDB.ListContacts("", "")
	if a.wcClient != nil {
		a.WCState.ActiveSessions = a.wcClient.ListActiveSessions()
	}
	a.refreshBalancesAsync(acc)
}

func (a *WalletApp) Render(ctx *ui.Context) {
	if !a.silentRender.Swap(false) {
		a.noteUserActivity()
	}
	pal := a.themeMgr.Current()
	components.ApplyTheme(ctx, components.ThemeConfig{
		Background: pal.Background, Surface: pal.Surface, SurfaceAlt: pal.SurfaceAlt, Border: pal.Border,
		Primary: pal.Primary, PrimaryFg: pal.PrimaryFg, TextMain: pal.TextMain, TextMuted: pal.TextMuted,
		Success: pal.Success, Warning: pal.Warning, Danger: pal.Danger,
	})

	a.mu.Lock()
	page := a.Page
	accounts := append([]model.AccountMeta(nil), a.Accounts...)
	activeAcc := a.ActiveAccount
	toast := a.GlobalToast
	totalUSD := a.TotalUSD
	hideBal := a.Prefs.HideBalance
	chartPts := append([]infra.PriceChartPoint(nil), a.Chart7D[a.ChartSymbol]...)
	chartSym := a.ChartSymbol
	a.mu.Unlock()

	if toast != "" {
		components.Alert(ctx, toast)
	}

	switch page {
	case "welcome":
		components.Container(ctx, func() {
			components.Title(ctx, a.loc.T("app.title"))
			components.Button(ctx, a.loc.T("wallet.create"), func() {
				if err := a.CreateState.InitNew(); err == nil {
					a.setPage("create")
				}
			})
			components.Button(ctx, a.loc.T("wallet.import"), func() { a.setPage("import") })
		})
	case "create":
		pages.RenderCreateWalletPage(ctx, &a.CreateState, a.vaultMgr, func(acc model.AccountMeta) {
			a.mu.Lock()
			a.Accounts = a.vaultMgr.GetAccounts()
			a.Unlocked = true
			a.loadAccountDataLocked(acc)
			a.rememberAccountLocked(acc.ID)
			a.Page = "dashboard"
			a.mu.Unlock()
		}, func() { a.setPage("welcome") })
	case "import":
		pages.RenderImportWalletPage(ctx, &a.ImportState, a.vaultMgr, func(acc model.AccountMeta) {
			a.mu.Lock()
			a.Accounts = a.vaultMgr.GetAccounts()
			a.Unlocked = true
			a.loadAccountDataLocked(acc)
			a.rememberAccountLocked(acc.ID)
			a.Page = "dashboard"
			a.mu.Unlock()
		}, func() { a.setPage("welcome") })
	case "unlock":
		components.Container(ctx, func() {
			components.Title(ctx, a.loc.T("wallet.unlock"))
			components.PasswordInput(ctx, a.loc.T("wallet.pwd_placeholder"), &a.UnlockPwd)
			components.Button(ctx, a.loc.T("wallet.unlock"), func() {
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
				a.Accounts = a.vaultMgr.GetAccounts()
				if len(a.Accounts) > 0 {
					acc := a.lastAccountLocked()
					a.loadAccountDataLocked(acc)
					a.rememberAccountLocked(acc.ID)
				}
				a.Unlocked = true
				a.Page = "dashboard"
				a.mu.Unlock()
			})
		})
	case "dashboard":
		var recent []string
		for _, tx := range a.HistoryView.Txs {
			if len(recent) >= 8 {
				break
			}
			amt := MaskDisplay(tx.AmountDisplay, hideBal)
			recent = append(recent, fmt.Sprintf("%s %s %s", tx.Chain, tx.Status, amt))
		}
		pages.RenderDashboardPage(
			ctx, a.loc, accounts, activeAcc, totalUSD, hideBal, a.dashTab,
			func() {
				a.mu.Lock()
				a.Prefs.HideBalance = !a.Prefs.HideBalance
				pages.SaveUserPreferences(a.cacheDB, a.Prefs)
				a.mu.Unlock()
			},
			func() { a.setPage("accounts") },
			func() { a.setPage("security") },
			func(nextPage string) {
				if nextPage == "lock" {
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
			},
			func(i int) { a.dashTab = i },
			recent,
		)
		if len(chartPts) > 0 {
			vals := make([]float64, len(chartPts))
			for i, pt := range chartPts {
				vals[i] = pt.PriceUSD
			}
			components.Sparkline(ctx, fmt.Sprintf("%s 7D Trend", chartSym), vals)
		}
	case "send":
		a.renderSendPage(ctx, activeAcc)
	case "receive":
		pages.RenderReceivePage(ctx, activeAcc, a.ReceiveChain, func(ch string) { a.ReceiveChain = ch }, func() { a.setPage("dashboard") })
	case "history":
		a.HistoryView.Render(ctx, activeAcc, hideBal, a.setPage)
	case "contacts":
		a.renderContactsPage(ctx)
	case "wc":
		a.renderWalletConnectPage(ctx, activeAcc)
	case "networks":
		a.renderNetworksPage(ctx)
	case "security":
		pages.RenderSecurityPage(ctx, &a.SecurityState, a.vaultMgr, activeAcc, func() { a.setPage("dashboard") })
	case "settings":
		pages.RenderSettingsPage(ctx, a.cacheDB, a.themeMgr, a.loc, &a.Prefs, a.setPage)
	case "accounts":
		pages.RenderAccountsPage(ctx, a.loc, accounts, activeAcc, &a.accountQuery, func(target model.AccountMeta) {
			a.switchAccount(target.ID)
		}, func() { a.setPage("add-account") }, func() { a.setPage("dashboard") })
	case "add-account":
		pages.RenderAddAccountPage(ctx, a.loc, &a.addAccount, a.vaultMgr, func(acc model.AccountMeta) {
			a.mu.Lock()
			a.Accounts = a.vaultMgr.GetAccounts()
			a.loadAccountDataLocked(acc)
			a.rememberAccountLocked(acc.ID)
			a.Page = "dashboard"
			a.mu.Unlock()
		}, func() { a.setPage("accounts") })
	case "performance":
		a.renderPerformancePage(ctx)
	}
	a.renderWCOverlayModals(ctx, activeAcc)
}

func (a *WalletApp) setPage(p string) {
	a.mu.Lock()
	a.noteUserActivity()
	if a.Page == "create" && p != "create" {
		a.CreateState = pages.CreateWalletState{}
	}
	if (a.Page == "import" || a.Page == "add-account") && p != "import" && p != "add-account" {
		a.clearAccountInputsLocked()
	}
	if a.Page == "security" && p != "security" {
		a.SecurityState = pages.SecurityPageState{}
	}
	if a.Page == "send" && p != "send" && !a.SendState.Submitting {
		a.SendState.PasswordInput = ""
		a.preflight = nil
	}
	a.GlobalToast = ""
	a.Page = p
	a.mu.Unlock()
}

func (a *WalletApp) renderNetworksPage(ctx *ui.Context) {
	components.Container(ctx, func() {
		components.Row(ctx, func() {
			components.Button(ctx, "←", func() { a.setPage("dashboard") })
			components.Title(ctx, "网络与 RPC 管理")
		})
		if a.NetworksState.StatusMsg != "" {
			components.Alert(ctx, a.NetworksState.StatusMsg)
		}
		components.Card(ctx, func() {
			components.Input(ctx, "网络名称", &a.NetworksState.NameInput)
			components.Input(ctx, "HTTPS RPC URL", &a.NetworksState.RPCInput)
			components.Input(ctx, "原生代币符号", &a.NetworksState.SymbolInput)
			components.Button(ctx, "探测并保存网络", func() {
				if a.NetworksState.Probing {
					return
				}
				a.NetworksState.Probing = true
				name, rpcURL, sym, exp, isOP := a.NetworksState.NameInput, a.NetworksState.RPCInput, a.NetworksState.SymbolInput, a.NetworksState.ExplorerInput, a.NetworksState.IsOPStack
				go func() {
					defer func() {
						a.NetworksState.Probing = false
						a.triggerRender()
					}()
					cctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
					defer cancel()
					cfg, err := a.evmSvc.AddCustomChain(cctx, name, rpcURL, sym, exp, isOP)
					if err != nil {
						a.NetworksState.StatusMsg = err.Error()
						return
					}
					a.mu.Lock()
					a.Chains, _ = a.cacheDB.LoadAllChains()
					a.ActiveChainID = cfg.ChainID
					a.NetworksState.StatusMsg = fmt.Sprintf("已添加 %s (ChainID: %d)", cfg.Name, cfg.ChainID)
					a.mu.Unlock()
				}()
			})
		})
		for _, ch := range a.Chains {
			item := ch
			components.Card(ctx, func() {
				components.Text(ctx, fmt.Sprintf("%s (ChainID: %d)", item.Name, item.ChainID))
				components.Button(ctx, "切换至此网络", func() {
					a.mu.Lock()
					a.ActiveChainID = item.ChainID
					a.mu.Unlock()
					a.refreshBalancesAsync(a.ActiveAccount)
				})
			})
		}
	})
}

func (a *WalletApp) renderSendPage(ctx *ui.Context, acc model.AccountMeta) {
	components.Container(ctx, func() {
		components.Row(ctx, func() {
			components.Button(ctx, "←", func() {
				if a.SendState.Submitting {
					return
				}
				a.setPage("dashboard")
			})
			components.Title(ctx, a.loc.T("nav.send"))
		})
		if a.SendState.Submitting {
			components.Text(ctx, "正在处理交易… 请等待广播结果，避免重复付款。")
			return
		}
		components.Row(ctx, func() {
			for _, ch := range []string{"ETH", "BTC", "SOL"} {
				c := ch
				components.Button(ctx, c, func() {
					a.SendState.Chain = c
					a.SendState.AssetSymbol = "NATIVE"
					a.SendState.TokenContract = ""
				})
			}
		})
		components.Input(ctx, "收款地址", &a.SendState.RecipientInput)
		components.Button(ctx, "校验地址", func() {
			rep, err := a.cacheDB.InspectRecipientBeforeSend(a.SendState.Chain, a.ActiveChainID, a.SendState.RecipientInput)
			if err != nil {
				a.SendState.ErrorMsg = err.Error()
				return
			}
			a.SendState.ErrorMsg = ""
			a.SendState.GuardAlert = rep.CrossChainAlert
			if rep.MatchedContact != nil {
				a.SendState.MatchedLabel = rep.MatchedContact.Label
			}
		})
		if a.SendState.MatchedLabel != "" {
			components.Text(ctx, "✅ 联系人: "+a.SendState.MatchedLabel)
		}
		if a.SendState.GuardAlert != "" {
			components.Alert(ctx, "⚠️ "+a.SendState.GuardAlert)
		}
		components.Input(ctx, "转账数量", &a.SendState.AmountInput)
		if a.SendState.Chain == "ETH" {
			components.Input(ctx, "代币合约（留空为原生 ETH）", &a.SendState.TokenContract)
		}
		if a.SendState.Chain == "SOL" {
			components.Input(ctx, "代币 Mint（留空为原生 SOL）", &a.SendState.TokenContract)
		}
		if a.SendState.Chain == "BTC" {
			components.Text(ctx, "当前仅支持 Native SegWit (bc1q) 发送与签名，暂不可使用 Taproot / Legacy。")
		}
		components.PasswordInput(ctx, "输入解锁密码", &a.SendState.PasswordInput)
		if a.SendState.PreflightRunning {
			components.Text(ctx, "正在链上预演…")
		}
		if a.preflight != nil && a.preflight.Valid(time.Now(), acc, a.SendState.Chain, a.ActiveChainID, a.SendState.RecipientInput, a.SendState.AmountInput, a.SendState.TokenContract) {
			components.Text(ctx, "预演有效至 "+a.preflight.ExpiresAt.Format("15:04:05")+" · "+a.preflight.FeeSummary)
		}
		if a.SendState.ErrorMsg != "" {
			components.Alert(ctx, a.SendState.ErrorMsg)
		}
		components.Button(ctx, "预演（45 秒有效）", func() { a.runPreflight(acc) })
		components.Button(ctx, "确认发送", func() { a.executeSendAsync(acc) })
	})
}

func (a *WalletApp) runPreflight(acc model.AccountMeta) {
	a.mu.Lock()
	if a.SendState.Submitting || a.SendState.PreflightRunning {
		a.mu.Unlock()
		return
	}
	toAddr := strings.TrimSpace(a.SendState.RecipientInput)
	amtStr := strings.TrimSpace(a.SendState.AmountInput)
	token := strings.TrimSpace(a.SendState.TokenContract)
	chain := a.SendState.Chain
	chainID := a.ActiveChainID
	tokenDecimals := a.SendState.TokenDecimals
	if acc.Type == model.AccountWatchOnly {
		a.SendState.ErrorMsg = "观察钱包为只读模式，无法发起转账"
		a.mu.Unlock()
		return
	}
	if toAddr == "" || amtStr == "" {
		a.SendState.ErrorMsg = "请填写收款地址和转账数量"
		a.mu.Unlock()
		return
	}
	a.SendState.ErrorMsg = ""
	a.preflight = nil
	a.SendState.PreflightRunning = true
	a.mu.Unlock()

	go func() {
		defer func() {
			a.mu.Lock()
			a.SendState.PreflightRunning = false
			a.mu.Unlock()
			a.triggerRender()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		pf, err := a.performPreflight(ctx, acc, chain, chainID, toAddr, amtStr, token, tokenDecimals)
		a.mu.Lock()
		if err != nil {
			a.SendState.ErrorMsg = err.Error()
			a.SendState.PasswordInput = ""
			a.preflight = nil
		} else {
			a.preflight = pf
		}
		a.mu.Unlock()
	}()
}

func (a *WalletApp) performPreflight(ctx context.Context, acc model.AccountMeta, chain string, chainID uint64, to, amount, token string, tokenDecimals uint8) (*Preflight, error) {
	now := time.Now()
	pf := &Preflight{
		Chain: chain, ChainID: chainID, FromAccountID: acc.ID,
		ToAddress: to, Contract: token, Amount: amount,
		ExpiresAt: now.Add(PreflightTTL), CreatedAt: now,
	}
	switch chain {
	case "ETH":
		dec := uint8(18)
		toHex := to
		value := (*big.Int)(nil)
		var data []byte
		if token != "" {
			dec = tokenDecimals
			if dec == 0 {
				dec = 18
			}
			amt, err := DecimalToBaseUnits(amount, dec)
			if err != nil {
				return nil, err
			}
			encoded, err := evm.EncodeERC20Transfer(to, amt)
			if err != nil {
				return nil, err
			}
			data = encoded
			toHex = token
			value = big.NewInt(0)
		} else {
			amt, err := DecimalToBaseUnits(amount, 18)
			if err != nil {
				return nil, err
			}
			value = amt
		}
		got, err := a.evmSvc.PreflightCall(ctx, chainID, acc.Addresses.ETH, toHex, value, data, big.NewInt(1.5e9), big.NewInt(25e9))
		if err != nil {
			return nil, err
		}
		pf.GasLimit = got.GasLimit
		pf.Nonce = got.Nonce
		pf.FeeSummary = FormatEVMPreflight(got.GasLimit, got.Nonce, got.ChainID)
	case "BTC":
		fromBTC, err := NativeSegWitSendAddress(acc)
		if err != nil {
			return nil, err
		}
		satsBI, err := DecimalToBaseUnits(amount, 8)
		if err != nil {
			return nil, err
		}
		utxos, err := a.btcCli.GetAddressUTXOs(ctx, fromBTC, true)
		if err != nil {
			return nil, err
		}
		const feeRate int64 = 20
		sel, err := btc.SelectCoinsForAddress(utxos, satsBI.Int64(), feeRate, fromBTC, to)
		if err != nil {
			return nil, err
		}
		pf.FeeRateSatVB = feeRate
		pf.FeeSummary = FormatBTCPreflight(len(sel.Selected), sel.FeeSats, sel.ChangeSats, feeRate)
	case "SOL":
		dec := uint8(9)
		if token != "" {
			dec = tokenDecimals
			if dec == 0 {
				dec = 9
			}
		}
		amt, err := DecimalToBaseUnits(amount, dec)
		if err != nil {
			return nil, err
		}
		var got *sol.SimulateResult
		if token == "" {
			got, err = a.solSvc.SimulateUnsignedNative(ctx, acc.Addresses.SOL, to, amt.Uint64())
		} else {
			got, err = a.solSvc.SimulateUnsignedToken(ctx, acc.Addresses.SOL, token, to, amt.Uint64(), dec)
		}
		if err != nil {
			return nil, err
		}
		pf.FeeSummary = FormatSOLPreflight(got.UnitsConsumed)
	default:
		return nil, fmt.Errorf("不支持的网络")
	}
	if IsLocalDraftSummary(pf.FeeSummary) || pf.FeeSummary == "" {
		return nil, fmt.Errorf("链上预演未返回有效结果")
	}
	return pf, nil
}

func (a *WalletApp) executeSendAsync(acc model.AccountMeta) {
	a.mu.Lock()
	if a.SendState.Submitting || !a.Unlocked || acc.Type == model.AccountWatchOnly || acc.ID != a.ActiveAccount.ID {
		if acc.Type == model.AccountWatchOnly {
			a.SendState.ErrorMsg = "观察钱包为只读模式，无法发起转账"
		}
		a.mu.Unlock()
		return
	}
	chain := a.SendState.Chain
	toAddr := strings.TrimSpace(a.SendState.RecipientInput)
	amtStr := strings.TrimSpace(a.SendState.AmountInput)
	token := a.SendState.TokenContract
	if a.preflight == nil || !a.preflight.Valid(time.Now(), acc, chain, a.ActiveChainID, toAddr, amtStr, token) {
		a.SendState.PasswordInput = ""
		a.SendState.ErrorMsg = "请先完成 45 秒有效期内的交易预演"
		a.mu.Unlock()
		return
	}
	pwd := a.SendState.PasswordInput
	tokenDecimals := a.SendState.TokenDecimals
	gasCap := a.preflight.GasLimit
	feeRate := a.preflight.FeeRateSatVB
	if feeRate <= 0 {
		feeRate = 20
	}
	a.SendState.PasswordInput = ""
	a.SendState.Submitting = true
	a.SendState.ErrorMsg = ""
	chainID := a.ActiveChainID
	a.mu.Unlock()

	go func() {
		persisted := false
		var sendErr error
		defer func() {
			a.mu.Lock()
			a.SendState.Submitting = false
			if persisted && sendErr != nil {
				a.GlobalToast = "广播结果未知。请先核对交易哈希，避免重复付款。"
				a.Page = "history"
				a.preflight = nil
			} else if sendErr != nil {
				a.SendState.ErrorMsg = sendErr.Error()
			}
			a.mu.Unlock()
			a.triggerRender()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()

		fromAddr := SenderAddress(acc, chain)
		if chain == "BTC" {
			native, err := NativeSegWitSendAddress(acc)
			if err != nil {
				sendErr = err
				return
			}
			fromAddr = native
		}
		var txHash string
		sendErr = a.vaultMgr.WithAddressSecret(acc.ID, chain, pwd, fromAddr, func(secret []byte) error {
			outbound, signedBroadcast, err := a.signOutbound(ctx, acc, chain, chainID, fromAddr, toAddr, amtStr, token, tokenDecimals, secret, gasCap, feeRate)
			if err != nil {
				return err
			}
			res, commitErr := CommitSignedOutbound(
				func(tx SignedOutbound) error {
					if err := a.cacheDB.UpsertTransaction(PendingRecordFromSigned(acc, tx)); err != nil {
						return err
					}
					a.reloadHistory(acc)
					return nil
				},
				func(tx SignedOutbound) error { return signedBroadcast(tx) },
				func(tx SignedOutbound) {
					if a.tracker != nil {
						a.tracker.Track(TrackedTxFromSigned(tx))
					}
				},
				outbound,
			)
			persisted = res.Persisted
			if commitErr != nil {
				return commitErr
			}
			txHash = outbound.Hash
			return nil
		})
		if sendErr != nil {
			return
		}
		a.mu.Lock()
		a.GlobalToast = fmt.Sprintf("%s 交易已广播: %s", chain, txHash)
		a.Page = "history"
		a.preflight = nil
		a.mu.Unlock()
	}()
}

func (a *WalletApp) signOutbound(
	ctx context.Context,
	acc model.AccountMeta,
	chain string,
	chainID uint64,
	fromAddr, toAddr, amtStr, token string,
	tokenDecimals uint8,
	secret []byte,
	gasCap uint64,
	feeRate int64,
) (SignedOutbound, func(SignedOutbound) error, error) {
	now := time.Now().Unix()
	switch chain {
	case "ETH":
		dec := uint8(18)
		toHex := toAddr
		value := (*big.Int)(nil)
		var data []byte
		if token != "" {
			dec = tokenDecimals
			if dec == 0 {
				dec = 18
			}
			valWei, err := DecimalToBaseUnits(amtStr, dec)
			if err != nil {
				return SignedOutbound{}, nil, err
			}
			encoded, err := evm.EncodeERC20Transfer(toAddr, valWei)
			if err != nil {
				return SignedOutbound{}, nil, err
			}
			data = encoded
			toHex = token
			value = big.NewInt(0)
		} else {
			valWei, err := DecimalToBaseUnits(amtStr, 18)
			if err != nil {
				return SignedOutbound{}, nil, err
			}
			value = valWei
		}
		if gasCap == 0 {
			return SignedOutbound{}, nil, fmt.Errorf("缺少预检 Gas 上限")
		}
		signed, err := a.evmSvc.SignETH(ctx, chainID, string(secret), toHex, value, big.NewInt(1.5e9), big.NewInt(25e9), data, gasCap)
		if err != nil {
			return SignedOutbound{}, nil, err
		}
		out := SignedOutbound{
			Hash: signed.Hash, Chain: "ETH", ChainID: chainID, From: fromAddr, To: toAddr,
			Amount: amtStr, Nonce: signed.Nonce, CreatedAt: now,
		}
		return out, func(SignedOutbound) error {
			return a.evmSvc.BroadcastSignedTx(ctx, chainID, signed.Tx)
		}, nil
	case "BTC":
		satsBI, err := DecimalToBaseUnits(amtStr, 8)
		if err != nil {
			return SignedOutbound{}, nil, err
		}
		sats := satsBI.Int64()
		utxos, err := a.btcCli.GetAddressUTXOs(ctx, fromAddr, true)
		if err != nil {
			return SignedOutbound{}, nil, err
		}
		sel, err := btc.SelectCoinsForAddress(utxos, sats, feeRate, fromAddr, toAddr)
		if err != nil {
			return SignedOutbound{}, nil, err
		}
		rawHex, err := btc.BuildAndSignP2WPKH(string(secret), toAddr, fromAddr, sats, sel)
		if err != nil {
			return SignedOutbound{}, nil, err
		}
		txid, err := btc.TransactionID(rawHex)
		if err != nil {
			return SignedOutbound{}, nil, err
		}
		first := ""
		if len(sel.Selected) > 0 {
			first = fmt.Sprintf("%s:%d", sel.Selected[0].TxID, sel.Selected[0].Vout)
		}
		out := SignedOutbound{
			Hash: txid, Chain: "BTC", From: fromAddr, To: toAddr, Amount: amtStr,
			FeeDisplay: fmt.Sprintf("%d sat", sel.FeeSats), RawTxHex: rawHex, FirstInput: first,
			CanRBF: true, CreatedAt: now,
		}
		return out, func(tx SignedOutbound) error {
			_, err := a.btcCli.BroadcastTx(ctx, tx.RawTxHex)
			return err
		}, nil
	case "SOL":
		dec := uint8(9)
		if token != "" {
			dec = tokenDecimals
			if dec == 0 {
				dec = 9
			}
		}
		amt, err := DecimalToBaseUnits(amtStr, dec)
		if err != nil {
			return SignedOutbound{}, nil, err
		}
		var signed *sol.SignedSOLTx
		if token != "" {
			signed, _, err = a.solSvc.SignSPLOrToken2022(ctx, string(secret), token, toAddr, amt.Uint64(), dec)
		} else {
			signed, err = a.solSvc.SignNativeSOL(ctx, string(secret), toAddr, amt.Uint64(), 5000)
		}
		if err != nil {
			return SignedOutbound{}, nil, err
		}
		out := SignedOutbound{
			Hash: signed.Sig, Chain: "SOL", From: fromAddr, To: toAddr, Amount: amtStr, CreatedAt: now,
		}
		return out, func(SignedOutbound) error {
			_, err := a.solSvc.BroadcastSOL(ctx, signed.Tx)
			return err
		}, nil
	default:
		return SignedOutbound{}, nil, fmt.Errorf("不支持的网络")
	}
}

func (a *WalletApp) reloadHistory(acc model.AccountMeta) {
	if a.HistoryView == nil {
		return
	}
	records, err := a.cacheDB.ListTransactionsByAccount(acc.ID, 50, 0)
	if err != nil {
		return
	}
	items := make([]pages.HistoryTxItem, 0, len(records))
	for _, r := range records {
		var prevIns []btc.PrevUTXO
		if r.PrevInputsJSON != "" {
			_ = json.Unmarshal([]byte(r.PrevInputsJSON), &prevIns)
		}
		items = append(items, pages.HistoryTxItem{
			Hash: r.Hash, Chain: r.Chain, ChainID: r.ChainID, Direction: r.Direction,
			ToAddress: r.ToAddress, AmountDisplay: r.AmountDisplay, FeeDisplay: r.FeeDisplay,
			Status: pages.TxStatus(r.Status), Timestamp: r.CreatedAt, Nonce: r.Nonce,
			RawTxHex: r.RawTxHex, PrevInputs: prevIns, CanRBF: r.CanRBF,
		})
	}
	a.mu.Lock()
	a.HistoryView.Txs = items
	a.mu.Unlock()
}

func (a *WalletApp) renderPerformancePage(ctx *ui.Context) {
	components.Container(ctx, func() {
		components.Row(ctx, func() {
			components.SecondaryButton(ctx, "←", func() { a.setPage("dashboard") })
			components.Title(ctx, "收益曲线")
		})
		components.Text(ctx, "仅原生 ETH / BTC / SOL。窗口内相对入账前一快照的价格变化，不含代币美元合计。")
		if len(a.yieldVals) > 1 {
			components.Sparkline(ctx, "窗口收益 USD", a.yieldVals)
		} else {
			components.Text(ctx, "快照不足，暂无曲线。")
		}
		components.Button(ctx, "记录当前快照", func() {
			a.mu.Lock()
			mark := infra.PortfolioMark{
				AccountID: a.ActiveAccount.ID, Scope: "native", BTCAddr: a.ActiveAccount.ActiveBTCAddress(),
				ETHQty: a.NativeBal["ETH"], BTCQty: a.NativeBal["BTC"], SOLQty: a.NativeBal["SOL"],
				ETHUSD: a.Prices["ETH"].USD, BTCUSD: a.Prices["BTC"].USD, SOLUSD: a.Prices["SOL"].USD,
			}
			_ = a.cacheDB.InsertPortfolioMark(mark)
			if marks, err := a.cacheDB.ListPortfolioMarks(a.ActiveAccount.ID, "native", mark.BTCAddr, time.Now().Add(-90*24*time.Hour).Unix()); err == nil {
				pts := infra.ComputeYieldCurve(marks)
				a.yieldVals = a.yieldVals[:0]
				for _, p := range pts {
					a.yieldVals = append(a.yieldVals, p.YieldUSD)
				}
			}
			a.mu.Unlock()
		})
	})
}

func (a *WalletApp) renderContactsPage(ctx *ui.Context) {
	components.Container(ctx, func() {
		components.Row(ctx, func() {
			components.Button(ctx, "←", func() { a.setPage("dashboard") })
			components.Title(ctx, a.loc.T("nav.contacts"))
		})
		components.Input(ctx, "联系人名称", &a.ContactsState.NewLabel)
		components.Input(ctx, "钱包地址", &a.ContactsState.NewAddress)
		components.Button(ctx, "保存联系人", func() {
			_, _, err := a.cacheDB.UpsertContact(infra.ContactRecord{Label: a.ContactsState.NewLabel, Chain: a.ContactsState.NewChain, Address: a.ContactsState.NewAddress})
			if err != nil {
				a.ContactsState.StatusMsg = err.Error()
				return
			}
			a.ContactsState.Items, _ = a.cacheDB.ListContacts("", "")
		})
		for _, item := range a.ContactsState.Items {
			rec := item
			components.Text(ctx, fmt.Sprintf("[%s] %s - %s", rec.Chain, rec.Label, rec.Address))
		}
	})
}

func (a *WalletApp) renderWalletConnectPage(ctx *ui.Context, acc model.AccountMeta) {
	components.Container(ctx, func() {
		components.Row(ctx, func() {
			components.Button(ctx, "←", func() { a.setPage("dashboard") })
			components.Title(ctx, a.loc.T("nav.wc"))
		})
		components.Input(ctx, "粘贴 WalletConnect v2 URI", &a.WCState.URIInput)
		components.Button(ctx, "连接 DApp", func() { _ = a.wcClient.Pair(a.WCState.URIInput) })
	})
}

func (a *WalletApp) renderWCOverlayModals(ctx *ui.Context, acc model.AccountMeta) {
	a.mu.Lock()
	prop := a.WCState.PendingProposal
	signReq := a.WCState.PendingSignReq
	unlocked := a.Unlocked
	chains := append([]model.ChainConfig(nil), a.Chains...)
	activeID := a.ActiveChainID
	a.mu.Unlock()

	if prop != nil {
		ids := enabledEVMChainIDs(chains, activeID)
		origin := strings.TrimSpace(prop.ProposerURL)
		problem := ""
		if !unlocked || !canSignWalletConnect(acc) {
			problem = "该账户无法签名或钱包已锁定"
		} else if origin == "" || len(ids) == 0 {
			problem = "来源、请求的网络或权限不受支持"
		}
		components.Modal(ctx, func() {
			components.Title(ctx, "DApp 连接请求: "+prop.ProposerName)
			if origin != "" {
				components.Text(ctx, "应用声明的来源 · 未验证")
				components.CodeBlock(ctx, origin)
			}
			if problem != "" {
				components.Alert(ctx, problem)
			}
			components.Row(ctx, func() {
				if problem == "" {
					components.Button(ctx, "批准", func() {
						_, _ = a.wcClient.ApproveSession(*prop, acc.Addresses.ETH, ids)
						a.mu.Lock()
						a.WCState.PendingProposal = nil
						a.mu.Unlock()
					})
				}
				components.Button(ctx, "拒绝", func() {
					if a.wcClient != nil {
						_ = a.wcClient.RejectSessionRequest(prop.PairingTopic, prop.ID, "User rejected")
					}
					a.mu.Lock()
					a.WCState.PendingProposal = nil
					a.mu.Unlock()
				})
			})
		})
	}
	if signReq != nil {
		reviewErr := wc.ReviewSignRequest(*signReq, acc.Addresses.ETH, time.Now())
		if !unlocked || !canSignWalletConnect(acc) {
			reviewErr = fmt.Errorf("该账户无法签名或钱包已锁定")
		}
		components.Modal(ctx, func() {
			components.Title(ctx, "DApp 签名请求")
			if signReq.PeerURL != "" {
				components.Text(ctx, "应用声明的来源 · 未验证")
				components.CodeBlock(ctx, signReq.PeerURL)
			}
			components.Text(ctx, signReq.Summary)
			if reviewErr != nil {
				components.Alert(ctx, reviewErr.Error())
				components.Button(ctx, "关闭", func() {
					if a.wcClient != nil {
						_ = a.wcClient.RejectSessionRequest(signReq.SessionTopic, signReq.RequestID, "Rejected")
					}
					a.mu.Lock()
					a.WCState.PendingSignReq = nil
					a.WCState.SignPassword = ""
					a.mu.Unlock()
				})
				return
			}
			components.PasswordInput(ctx, "解锁密码", &a.WCState.SignPassword)
			components.Button(ctx, "确认签名", func() {
				if err := wc.ReviewSignRequest(*signReq, acc.Addresses.ETH, time.Now()); err != nil {
					a.mu.Lock()
					a.GlobalToast = err.Error()
					a.WCState.PendingSignReq = nil
					a.WCState.SignPassword = ""
					a.mu.Unlock()
					return
				}
				pwd := a.WCState.SignPassword
				a.WCState.SignPassword = ""
				_ = a.vaultMgr.WithDecryptedSecret(acc.ID, "ETH", pwd, func(secret []byte) error {
					switch signReq.Method {
					case "personal_sign":
						_, err := a.wcClient.HandlePersonalSign(*signReq, string(secret))
						return err
					case "eth_signTypedData_v4":
						_, err := a.wcClient.HandleSignTypedDataV4(*signReq, acc.Addresses.ETH, string(secret))
						return err
					}
					return nil
				})
				a.mu.Lock()
				a.WCState.PendingSignReq = nil
				a.mu.Unlock()
			})
		})
	}
}
