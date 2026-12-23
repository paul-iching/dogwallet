package main

import (
	"context"
	"flag"
	"fmt"
	"log"

	"github.com/egoist/mygo"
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

	mygoApp := mygo.NewApp(mygo.AppOptions{
		Title:  fmt.Sprintf("%s (%s)", cfg.App.WindowTitle, Version),
		Width:  cfg.App.WindowWidth,
		Height: cfg.App.WindowHeight,
	})

	var walletApp *ui.WalletApp

	mempoolPrimaryURL := ""
	if len(cfg.Networks.BTCMempoolAPIs) > 0 {
		mempoolPrimaryURL = cfg.Networks.BTCMempoolAPIs[0]
	}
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
				return
			}
			if saved, listErr := cacheDB.ListValidWCSessions(); listErr == nil && len(saved) > 0 {
				metas := make([]wc.SessionMeta, 0, len(saved))
				for _, s := range saved {
					metas = append(metas, wc.SessionMeta{
						Topic: s.Topic, PairingTopic: s.PairingTopic, SymKeyHex: s.SymKeyHex,
						PeerName: s.PeerName, PeerURL: s.PeerURL, PeerIcon: s.PeerIcon,
						ApprovedAccts: s.ApprovedAccts, Expiry: s.Expiry,
					})
				}
				_, _ = wcClient.RestoreSessions(metas)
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
		RenderHook:            mygoApp.RequestRender,
	})

	if err := mygoApp.Run(walletApp.Render); err != nil {
		log.Fatalf("MyGo 运行异常退出: %v", err)
	}
}
