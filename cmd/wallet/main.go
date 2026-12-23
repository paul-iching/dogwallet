package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"sync/atomic"

	"github.com/egoist/mygo"
	native "github.com/egoist/mygo/ui"

	"dogwallet/internal/chains/btc"
	"dogwallet/internal/chains/evm"
	"dogwallet/internal/chains/sol"
	"dogwallet/internal/config"
	"dogwallet/internal/infra"
	"dogwallet/internal/ui"
	"dogwallet/internal/ui/i18n"
	"dogwallet/internal/ui/pages"
	"dogwallet/internal/ui/theme"
	"dogwallet/internal/vault"
	"dogwallet/internal/wc"
)

var (
	Version   = "v1.0.0"
	BuildTime = "2026-12-11"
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

	var window atomic.Pointer[mygo.Window]
	var walletApp *ui.WalletApp

	mempoolPrimaryURL := ""
	if len(cfg.Networks.BTCMempoolAPIs) > 0 {
		mempoolPrimaryURL = cfg.Networks.BTCMempoolAPIs[0]
	}
	tracker := infra.NewTxTracker(rpcPool, mempoolPrimaryURL, func(ev infra.TxUpdateEvent) error {
		if err := cacheDB.UpdateTransactionStatus(ev.Hash, string(ev.NewStatus)); err != nil {
			return err
		}
		if walletApp != nil {
			walletApp.OnTxStatusUpdated(ev)
		}
		return nil
	})
	if pendingTxs, err := cacheDB.ListAllPendingTransactions(); err == nil {
		for _, tx := range pendingTxs {
			tracker.Track(infra.TrackedTx{
				AccountID: tx.AccountID, Hash: tx.Hash, Chain: tx.Chain, ChainID: tx.ChainID,
				FromAddress: tx.FromAddress, Nonce: tx.Nonce,
				FirstInput: tx.FirstInput, CreatedAt: tx.CreatedAt,
			})
		}
	}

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
		RenderHook: func() {
			if w := window.Load(); w != nil {
				w.Invalidate()
			}
		},
	})

	tracker.Start(cfg.Services.TxTrackerInterval())
	defer tracker.Stop()
	if err == nil {
		// Persistent SQLite sessions cannot authenticate peer identity or keys.
		go func() { _ = wcClient.Connect(context.Background()) }()
	}
	mygo.App.WhenReady(func() {
		window.Store(mygo.NewWindow(mygo.WindowOptions{
			Title: fmt.Sprintf("%s (%s)", cfg.App.WindowTitle, Version),
			Width: cfg.App.WindowWidth, Height: cfg.App.WindowHeight,
			Content: native.View(walletApp.Render),
		}))
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatalf("MyGo 运行异常退出: %v", err)
	}
}
