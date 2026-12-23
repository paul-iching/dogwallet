package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"time"

	"dogwallet/internal/chains/btc"
	"dogwallet/internal/chains/evm"
	"dogwallet/internal/chains/sol"
	"dogwallet/internal/config"
	"dogwallet/internal/income"
	"dogwallet/internal/infra"
	"dogwallet/internal/ui"
	"dogwallet/internal/ui/i18n"
	"dogwallet/internal/ui/pages"
	"dogwallet/internal/ui/theme"
	"dogwallet/internal/vault"
	"dogwallet/internal/wc"
	"github.com/egoist/mygo"
	mygui "github.com/egoist/mygo/ui"
)

var (
	Version   = "v1.0.0"
	BuildTime = "2026-12-21"
)

func main() {
	configPathFlag := flag.String("config", "", "config.json 配置文件路径")
	flag.Parse()

	cfg, loadedCfgPath, err := config.Load(*configPathFlag)
	if err != nil {
		log.Fatalf("加载配置失败: %v", err)
	}
	if loadedCfgPath != "" {
		log.Printf("已加载配置文件: %s", loadedCfgPath)
	}
	dataDir := cfg.App.DataDir

	vaultMgr, err := vault.NewManager(dataDir)
	if err != nil {
		log.Fatalf("初始化 Vault 失败: %v", err)
	}
	cacheDB, err := infra.NewCacheDB(dataDir)
	if err != nil {
		log.Fatalf("初始化 CacheDB 失败: %v", err)
	}
	cacheDB.SeedChains(cfg.Networks.EVMChains)

	rpcPool := infra.NewRPCPool()
	rpcPool.RegisterEndpoints("sol_mainnet", cfg.Networks.SolanaRPCs)
	chains, _ := cacheDB.LoadAllChains()
	for _, ch := range chains {
		rpcPool.RegisterEndpoints(fmt.Sprintf("evm_%d", ch.ChainID), ch.RPCURLs)
	}

	evmSvc := evm.NewService(rpcPool, cacheDB)
	solSvc := sol.NewService(rpcPool)
	btcCli := btc.NewMempoolClient(rpcPool, cfg.Networks.BTCMempoolAPIs)
	priceSvc := infra.NewPriceServiceWithConfig(cacheDB, infra.PriceServiceConfig{
		BaseURL:       cfg.Services.CoinGeckoBaseURL,
		Timeout:       cfg.Services.PriceTimeout(),
		SpotCacheTTL:  cfg.Services.SpotPriceCacheTTL(),
		ChartCacheTTL: cfg.Services.ChartCacheTTL(),
	})
	historyView := pages.NewHistoryView(vaultMgr, evmSvc, rpcPool)
	btcBase := ""
	if len(cfg.Networks.BTCMempoolAPIs) > 0 {
		btcBase = cfg.Networks.BTCMempoolAPIs[0]
	}
	incomeScan := income.NewScanner(cacheDB, rpcPool, btcBase)

	var walletApp *ui.WalletApp
	var win *mygo.Window

	mempoolPrimaryURL := btcBase
	tracker := infra.NewTxTracker(rpcPool, mempoolPrimaryURL, func(ev infra.TxUpdateEvent) {
		_ = cacheDB.UpdateTransactionStatus(ev.Hash, string(ev.NewStatus))
		if walletApp != nil {
			walletApp.OnTxStatusUpdated(ev)
		}
	})
	if pendingTxs, err := cacheDB.ListAllPendingTransactions(); err == nil {
		for _, tx := range pendingTxs {
			tracker.Track(infra.TrackedTx{
				Hash: tx.Hash, Chain: tx.Chain, ChainID: tx.ChainID,
				FromAddress: tx.FromAddress, Nonce: tx.Nonce,
				FirstInput: tx.FirstInput, CreatedAt: tx.CreatedAt,
			})
		}
	}
	tracker.Start(cfg.Services.TxTrackerInterval())
	defer tracker.Stop()

	wcClient, err := wc.NewClientWithRelay(
		cfg.WalletConnect.ProjectID,
		cfg.WalletConnect.RelayURL,
		func(prop wc.ProposalEvent) {
			if walletApp != nil {
				walletApp.OnWCProposal(prop)
			}
		},
		func(req wc.SignRequestEvent) {
			if walletApp != nil {
				walletApp.OnWCSignRequest(req)
			}
		},
	)
	if err != nil {
		log.Printf("WalletConnect 初始化失败（请检查 walletconnect.project_id 或 WC_PROJECT_ID）: %v", err)
	} else {
		go func() {
			if connErr := wcClient.Connect(context.Background()); connErr != nil {
				log.Printf("WalletConnect Relay 连接失败: %v", connErr)
			}
		}()
	}

	defaultPrefs := pages.UserPreferences{
		Theme:           theme.ThemeID(cfg.UI.Theme),
		Language:        i18n.LangCode(cfg.UI.Language),
		AutoLockMinutes: cfg.UI.AutoLockMinutes,
		HideBalance:     cfg.UI.HideBalance,
	}
	walletApp = ui.NewWalletApp(ui.AppDeps{
		VaultMgr:              vaultMgr,
		CacheDB:               cacheDB,
		RPCPool:               rpcPool,
		PriceSvc:              priceSvc,
		Tracker:               tracker,
		EvmSvc:                evmSvc,
		SolSvc:                solSvc,
		BtcCli:                btcCli,
		WCClient:              wcClient,
		History:               historyView,
		DefaultPrefs:          &defaultPrefs,
		MarketRefreshInterval: cfg.UI.MarketRefreshInterval(),
		IncomeScan:            incomeScan,
		RenderHook: func() {
			if win != nil {
				win.Invalidate()
			}
		},
	})
	historyView.SetRenderHook(func() {
		if win != nil {
			win.Invalidate()
		}
	})

	go func() {
		ticker := time.NewTicker(2 * time.Minute)
		for range ticker.C {
			accs := vaultMgr.GetAccounts()
			if len(accs) == 0 {
				continue
			}
			ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
			_ = incomeScan.SyncAccount(ctx, accs[0], accs[0].ActiveBTCAddress())
			cancel()
		}
	}()

	mygo.App.WhenReady(func() {
		win = mygo.NewWindow(mygo.WindowOptions{
			Title:  fmt.Sprintf("%s (%s)", cfg.App.WindowTitle, Version),
			Width:  cfg.App.WindowWidth,
			Height: cfg.App.WindowHeight,
			Content: mygui.View(func(c *mygui.Context) {
				walletApp.Render(c)
			}),
		})
	})
	mygo.App.Run()
}
