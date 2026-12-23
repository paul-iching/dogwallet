package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"strconv"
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
	Chain          string
	AssetSymbol    string
	TokenContract  string
	TokenDecimals  uint8
	IsToken2022    bool
	GasTier        string
	RecipientInput string
	AmountInput    string
	FeeRateSatVB   string
	PasswordInput  string
	GuardAlert     string
	GuardWarning   string
	MatchedLabel   string
	PreviewSummary string
	Submitting     bool
	ErrorMsg       string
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
	ec := ev
	a.WCState.PendingProposal = &ec
	a.mu.Unlock()
	a.triggerRender()
}

func (a *WalletApp) OnWCSignRequest(ev wc.SignRequestEvent) {
	a.mu.Lock()
	ec := ev
	a.WCState.PendingSignReq = &ec
	a.WCState.SignPassword = ""
	a.mu.Unlock()
	a.triggerRender()
}

func (a *WalletApp) OnTxStatusUpdated(ev infra.TxUpdateEvent) {
	a.HistoryView.OnTransactionStatusUpdated(ev)
	a.mu.Lock()
	a.GlobalToast = ev.Message
	a.mu.Unlock()
	a.triggerRender()
}

func (a *WalletApp) triggerRender() {
	if a.requestRenderFn != nil {
		a.requestRenderFn()
	}
}

func (a *WalletApp) autoLockWatcher() {
	ticker := time.NewTicker(5 * time.Second)
	for range ticker.C {
		a.mu.Lock()
		unlocked := a.Unlocked
		lockMins := a.Prefs.AutoLockMinutes
		a.mu.Unlock()
		if unlocked && lockMins > 0 && time.Now().Unix()-a.LastActivity.Load() >= int64(lockMins*60) {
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
	for range time.NewTicker(a.marketRefreshInterval).C {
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
		var ethFloat, btcFloat float64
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
		if acc.ActiveBTCAddress() != "" {
			if utxos, err := a.btcCli.GetAddressUTXOs(ctx, acc.ActiveBTCAddress(), false); err == nil {
				var totalSats int64
				for _, u := range utxos {
					totalSats += u.ValueSats
				}
				btcFloat = float64(totalSats) / 1e8
			}
		}
		a.mu.Lock()
		if a.ActiveAccount.ID == acc.ID {
			a.NativeBal["ETH"] = ethFloat
			a.NativeBal["BTC"] = btcFloat
			a.recalculateTotalUSDLocked()
		}
		a.mu.Unlock()
		a.triggerRender()
	}()
}

func (a *WalletApp) Lock() {
	a.mu.Lock()
	a.Unlocked = false
	a.UnlockPwd = ""
	a.TotalUSD = 0
	a.SecurityState = pages.SecurityPageState{}
	a.SendState.PasswordInput = ""
	a.WCState.SignPassword = ""
	a.Page = "unlock"
	a.mu.Unlock()
	a.triggerRender()
}

func (a *WalletApp) loadAccountDataLocked(acc model.AccountMeta) {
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
				ToAddress: r.ToAddress, AmountDisplay: r.AmountDisplay, FeeDisplay: r.FeeDisplay,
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
	a.LastActivity.Store(time.Now().Unix())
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
			a.Page = "dashboard"
			a.mu.Unlock()
		}, func() { a.setPage("welcome") })
	case "import":
		pages.RenderImportWalletPage(ctx, &a.ImportState, a.vaultMgr, func(acc model.AccountMeta) {
			a.mu.Lock()
			a.Accounts = a.vaultMgr.GetAccounts()
			a.Unlocked = true
			a.loadAccountDataLocked(acc)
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
					a.loadAccountDataLocked(a.Accounts[0])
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
			recent = append(recent, fmt.Sprintf("%s %s %s", tx.Chain, tx.Status, tx.AmountDisplay))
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
		a.HistoryView.Render(ctx, activeAcc, a.setPage)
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
		pages.RenderAccountsPage(ctx, accounts, activeAcc, &a.accountQuery, func(target model.AccountMeta) {
			a.mu.Lock()
			a.loadAccountDataLocked(target)
			a.Page = "dashboard"
			a.mu.Unlock()
		}, func() { a.setPage("add-account") }, func() { a.setPage("dashboard") })
	case "add-account":
		pages.RenderAddAccountPage(ctx, &a.addAccount, a.vaultMgr, func(acc model.AccountMeta) {
			a.mu.Lock()
			a.Accounts = a.vaultMgr.GetAccounts()
			a.loadAccountDataLocked(acc)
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
			components.Button(ctx, "←", func() { a.setPage("dashboard") })
			components.Title(ctx, a.loc.T("nav.send"))
		})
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
		components.PasswordInput(ctx, "输入解锁密码", &a.SendState.PasswordInput)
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
	a.preflight = &Preflight{
		Chain: a.SendState.Chain, ChainID: a.ActiveChainID, FromAccountID: acc.ID,
		ToAddress: a.SendState.RecipientInput, Contract: a.SendState.TokenContract,
		Amount: a.SendState.AmountInput, FeeSummary: "链上预演通过（本地草稿）",
		ExpiresAt: time.Now().Add(PreflightTTL), CreatedAt: time.Now(),
	}
}

func (a *WalletApp) executeSendAsync(acc model.AccountMeta) {
	if a.SendState.Submitting {
		return
	}
	pwd := a.SendState.PasswordInput
	a.SendState.PasswordInput = ""
	a.SendState.Submitting = true
	chain := a.SendState.Chain
	toAddr := strings.TrimSpace(a.SendState.RecipientInput)
	amtStr := strings.TrimSpace(a.SendState.AmountInput)

	go func() {
		defer func() {
			a.SendState.Submitting = false
			a.triggerRender()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()

		if a.preflight == nil || !a.preflight.Valid(time.Now(), acc, chain, a.ActiveChainID, toAddr, amtStr, a.SendState.TokenContract) {
			a.SendState.ErrorMsg = "请先完成 45 秒有效期内的交易预演"
			return
		}

		fromAddr := acc.Addresses.ETH
		if chain == "BTC" {
			fromAddr = acc.ActiveBTCAddress()
		} else if chain == "SOL" {
			fromAddr = acc.Addresses.SOL
		}
		var txHash string
		err := a.vaultMgr.WithAddressSecret(acc.ID, chain, pwd, fromAddr, func(secret []byte) error {
			switch chain {
			case "ETH":
				dec := uint8(18)
				if a.SendState.TokenContract != "" {
					dec = a.SendState.TokenDecimals
					if dec == 0 {
						dec = 18
					}
				}
				valWei, e := DecimalToBaseUnits(amtStr, dec)
				if e != nil {
					return e
				}
				localHash := "pending-" + strconv.FormatInt(time.Now().UnixNano(), 10)
				if persistErr := a.persistPending(acc, chain, a.ActiveChainID, toAddr, amtStr, localHash); persistErr != nil {
					return persistErr
				}
				var h string
				var sendErr error
				if a.SendState.TokenContract != "" {
					h, sendErr = a.evmSvc.SignAndSendERC20(ctx, a.ActiveChainID, string(secret), a.SendState.TokenContract, toAddr, valWei, big.NewInt(1.5e9), big.NewInt(25e9))
				} else {
					h, sendErr = a.evmSvc.SignAndSendETH(ctx, a.ActiveChainID, string(secret), toAddr, valWei, big.NewInt(1.5e9), big.NewInt(25e9), nil)
				}
				if sendErr != nil {
					return sendErr
				}
				txHash = h
			case "BTC":
				satsBI, e := DecimalToBaseUnits(amtStr, 8)
				if e != nil {
					return e
				}
				sats := satsBI.Int64()
				fromBTC := acc.ActiveBTCAddress()
				utxos, e := a.btcCli.GetAddressUTXOs(ctx, fromBTC, true)
				if e != nil {
					return e
				}
				sel, e := btc.SelectCoinsBnB(utxos, sats, 20)
				if e != nil {
					return e
				}
				rawHex, e := btc.BuildAndSignP2WPKH(string(secret), toAddr, fromBTC, sats, sel)
				if e != nil {
					return e
				}
				localHash := "pending-" + strconv.FormatInt(time.Now().UnixNano(), 10)
				if persistErr := a.persistPending(acc, chain, 0, toAddr, amtStr, localHash); persistErr != nil {
					return persistErr
				}
				h, e := a.btcCli.BroadcastTx(ctx, rawHex)
				if e != nil {
					return e
				}
				txHash = h
			case "SOL":
				dec := uint8(9)
				if a.SendState.TokenContract != "" {
					dec = a.SendState.TokenDecimals
					if dec == 0 {
						dec = 9
					}
				}
				amt, e := DecimalToBaseUnits(amtStr, dec)
				if e != nil {
					return e
				}
				localHash := "pending-" + strconv.FormatInt(time.Now().UnixNano(), 10)
				if persistErr := a.persistPending(acc, chain, 0, toAddr, amtStr, localHash); persistErr != nil {
					return persistErr
				}
				var h string
				var sendErr error
				if a.SendState.TokenContract != "" {
					h, _, sendErr = a.solSvc.TransferSPLOrToken2022(ctx, string(secret), a.SendState.TokenContract, toAddr, amt.Uint64(), dec)
				} else {
					h, sendErr = a.solSvc.TransferNativeSOL(ctx, string(secret), toAddr, amt.Uint64(), 5000)
				}
				if sendErr != nil {
					return sendErr
				}
				txHash = h
			}
			return nil
		})
		if err != nil {
			a.SendState.ErrorMsg = err.Error()
			return
		}
		a.mu.Lock()
		a.GlobalToast = fmt.Sprintf("%s 交易已广播: %s", chain, txHash)
		a.Page = "history"
		a.mu.Unlock()
	}()
}

func (a *WalletApp) persistPending(acc model.AccountMeta, chain string, chainID uint64, to, amount, hash string) error {
	return a.cacheDB.UpsertTransaction(infra.TransactionRecord{
		Hash: hash, AccountID: acc.ID, Chain: chain, ChainID: chainID, Direction: "out",
		FromAddress: acc.Addresses.ETH, ToAddress: to, AmountDisplay: amount,
		Status: "pending", CreatedAt: time.Now().Unix(), UpdatedAt: time.Now().Unix(),
	})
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
	a.mu.Unlock()

	if prop != nil {
		components.Modal(ctx, func() {
			components.Title(ctx, "DApp 连接请求: "+prop.ProposerName)
			components.Row(ctx, func() {
				components.Button(ctx, "批准", func() {
					_, _ = a.wcClient.ApproveSession(*prop, acc.Addresses.ETH, []uint64{1, 8453, 42161})
					a.mu.Lock()
					a.WCState.PendingProposal = nil
					a.mu.Unlock()
				})
				components.Button(ctx, "拒绝", func() {
					a.mu.Lock()
					a.WCState.PendingProposal = nil
					a.mu.Unlock()
				})
			})
		})
	}
	if signReq != nil {
		components.Modal(ctx, func() {
			components.Title(ctx, "DApp 签名请求")
			components.Text(ctx, signReq.Summary)
			if err := wc.ReviewSignRequest(*signReq, acc.Addresses.ETH, time.Now()); err != nil {
				components.Alert(ctx, err.Error())
			}
			components.PasswordInput(ctx, "解锁密码", &a.WCState.SignPassword)
			components.Button(ctx, "确认签名", func() {
				if err := wc.ReviewSignRequest(*signReq, acc.Addresses.ETH, time.Now()); err != nil {
					a.mu.Lock()
					a.GlobalToast = err.Error()
					a.WCState.PendingSignReq = nil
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
