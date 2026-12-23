package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"dogwallet/internal/model"
	"dogwallet/internal/ui/theme"
)

const (
	EnvConfigPath   = "DOGWALLET_CONFIG"
	EnvWCProjectID  = "WC_PROJECT_ID"
	DefaultFileName = "config.json"
)

// AppConfig represents the unified application configuration loaded from config.json.
type AppConfig struct {
	App           AppSection           `json:"app"`
	UI            UISection            `json:"ui"`
	WalletConnect WalletConnectSection `json:"walletconnect"`
	Networks      NetworksSection      `json:"networks"`
	Services      ServicesSection      `json:"services"`
}

// AppSection configures application-level paths and desktop window properties.
type AppSection struct {
	DataDir      string `json:"data_dir"`
	WindowTitle  string `json:"window_title"`
	WindowWidth  int    `json:"window_width"`
	WindowHeight int    `json:"window_height"`
}

// UISection configures default user interface preferences and refresh intervals.
type UISection struct {
	Theme                string `json:"theme"`
	Language             string `json:"language"`
	AutoLockMinutes      int    `json:"auto_lock_minutes"`
	HideBalance          bool   `json:"hide_balance"`
	MarketRefreshSeconds int    `json:"market_refresh_seconds"`
}

// WalletConnectSection configures WalletConnect v2 relay and project credentials.
type WalletConnectSection struct {
	ProjectID string `json:"project_id"`
	RelayURL  string `json:"relay_url"`
}

// NetworksSection configures RPC endpoints and EVM chain definitions.
type NetworksSection struct {
	SolanaRPCs     []string            `json:"solana_rpcs"`
	BTCMempoolAPIs []string            `json:"btc_mempool_apis"`
	EVMChains      []model.ChainConfig `json:"evm_chains"`
}

// ServicesSection configures external API endpoints, timeouts, and polling intervals.
type ServicesSection struct {
	CoinGeckoBaseURL         string `json:"coingecko_base_url"`
	PriceTimeoutSeconds      int    `json:"price_timeout_seconds"`
	SpotPriceCacheTTLSeconds int    `json:"spot_price_cache_ttl_seconds"`
	ChartCacheTTLSeconds     int    `json:"chart_cache_ttl_seconds"`
	TxTrackerIntervalSeconds int    `json:"tx_tracker_interval_seconds"`
}

// DefaultConfig returns a complete AppConfig populated with safe production defaults.
func DefaultConfig() AppConfig {
	return AppConfig{
		App: AppSection{
			DataDir:      defaultDataDir(),
			WindowTitle:  "DogWallet",
			WindowWidth:  460,
			WindowHeight: 760,
		},
		UI: UISection{
			Theme:                string(theme.ThemeDarkSlate),
			Language:             "zh-CN",
			AutoLockMinutes:      5,
			HideBalance:          false,
			MarketRefreshSeconds: 60,
		},
		WalletConnect: WalletConnectSection{
			ProjectID: "dogwallet-default-project-id",
			RelayURL:  "wss://relay.walletconnect.com",
		},
		Networks: NetworksSection{
			SolanaRPCs: []string{
				"https://api.mainnet-beta.solana.com",
				"https://solana.publicnode.com",
			},
			BTCMempoolAPIs: []string{
				"https://mempool.space/api",
				"https://blockstream.info/api",
			},
			EVMChains: []model.ChainConfig{
				{
					ChainID:      1,
					Name:         "Ethereum Mainnet",
					RPCURLs:      []string{"https://eth.llamarpc.com", "https://rpc.ankr.com/eth", "https://ethereum-rpc.publicnode.com"},
					NativeSymbol: "ETH",
					Decimals:     18,
					ExplorerURL:  "https://etherscan.io",
					IsEIP1559:    true,
					IsBuiltin:    true,
					IsEnabled:    true,
				},
				{
					ChainID:      8453,
					Name:         "Base Mainnet",
					RPCURLs:      []string{"https://mainnet.base.org", "https://base-rpc.publicnode.com"},
					NativeSymbol: "ETH",
					Decimals:     18,
					ExplorerURL:  "https://basescan.org",
					IsEIP1559:    true,
					IsOPStack:    true,
					IsBuiltin:    true,
					IsEnabled:    true,
				},
				{
					ChainID:      42161,
					Name:         "Arbitrum One",
					RPCURLs:      []string{"https://arb1.arbitrum.io/rpc", "https://arbitrum-one-rpc.publicnode.com"},
					NativeSymbol: "ETH",
					Decimals:     18,
					ExplorerURL:  "https://arbiscan.io",
					IsEIP1559:    true,
					IsBuiltin:    true,
					IsEnabled:    true,
				},
			},
		},
		Services: ServicesSection{
			CoinGeckoBaseURL:         "https://api.coingecko.com/api/v3",
			PriceTimeoutSeconds:      10,
			SpotPriceCacheTTLSeconds: 60,
			ChartCacheTTLSeconds:     300,
			TxTrackerIntervalSeconds: 6,
		},
	}
}

// Load reads configuration from explicitPath, DOGWALLET_CONFIG, ./config.json, or <dataDir>/config.json.
// Missing optional config files fall back to DefaultConfig without error.
func Load(explicitPath string) (AppConfig, string, error) {
	cfg := DefaultConfig()
	resolved := resolvePath(explicitPath, cfg.App.DataDir)
	if resolved == "" {
		applyEnvOverrides(&cfg)
		cfg.Normalize()
		return cfg, "", nil
	}

	raw, err := os.ReadFile(resolved)
	if err != nil {
		if explicitPath == "" && errors.Is(err, os.ErrNotExist) {
			applyEnvOverrides(&cfg)
			cfg.Normalize()
			return cfg, "", nil
		}
		return cfg, resolved, fmt.Errorf("读取配置文件 %s 失败: %w", resolved, err)
	}

	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &cfg); err != nil {
			return cfg, resolved, fmt.Errorf("解析配置文件 %s 失败: %w", resolved, err)
		}
	}

	applyEnvOverrides(&cfg)
	cfg.Normalize()
	return cfg, resolved, nil
}

// Save writes cfg to path in indented JSON format.
func Save(path string, cfg AppConfig) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("配置文件路径不能为空")
	}
	cfg.Normalize()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	return os.WriteFile(path, raw, 0o600)
}

// Normalize ensures all required fields have valid, non-empty defaults.
func (c *AppConfig) Normalize() {
	def := DefaultConfig()
	c.App.DataDir = expandHome(strings.TrimSpace(c.App.DataDir))
	if c.App.DataDir == "" {
		c.App.DataDir = def.App.DataDir
	}
	if strings.TrimSpace(c.App.WindowTitle) == "" {
		c.App.WindowTitle = def.App.WindowTitle
	}
	if c.App.WindowWidth <= 0 {
		c.App.WindowWidth = def.App.WindowWidth
	}
	if c.App.WindowHeight <= 0 {
		c.App.WindowHeight = def.App.WindowHeight
	}
	c.UI.Theme = string(theme.Normalize(theme.ThemeID(strings.TrimSpace(c.UI.Theme))))
	if strings.TrimSpace(c.UI.Language) == "" {
		c.UI.Language = def.UI.Language
	}
	if c.UI.AutoLockMinutes < 0 {
		c.UI.AutoLockMinutes = def.UI.AutoLockMinutes
	}
	if c.UI.MarketRefreshSeconds <= 0 {
		c.UI.MarketRefreshSeconds = def.UI.MarketRefreshSeconds
	}
	if strings.TrimSpace(c.WalletConnect.ProjectID) == "" {
		c.WalletConnect.ProjectID = def.WalletConnect.ProjectID
	}
	if strings.TrimSpace(c.WalletConnect.RelayURL) == "" {
		c.WalletConnect.RelayURL = def.WalletConnect.RelayURL
	}
	if len(c.Networks.SolanaRPCs) == 0 {
		c.Networks.SolanaRPCs = def.Networks.SolanaRPCs
	}
	if len(c.Networks.BTCMempoolAPIs) == 0 {
		c.Networks.BTCMempoolAPIs = def.Networks.BTCMempoolAPIs
	}
	if len(c.Networks.EVMChains) == 0 {
		c.Networks.EVMChains = def.Networks.EVMChains
	}
	if strings.TrimSpace(c.Services.CoinGeckoBaseURL) == "" {
		c.Services.CoinGeckoBaseURL = def.Services.CoinGeckoBaseURL
	} else {
		c.Services.CoinGeckoBaseURL = strings.TrimRight(strings.TrimSpace(c.Services.CoinGeckoBaseURL), "/")
	}
	if c.Services.PriceTimeoutSeconds <= 0 {
		c.Services.PriceTimeoutSeconds = def.Services.PriceTimeoutSeconds
	}
	if c.Services.SpotPriceCacheTTLSeconds <= 0 {
		c.Services.SpotPriceCacheTTLSeconds = def.Services.SpotPriceCacheTTLSeconds
	}
	if c.Services.ChartCacheTTLSeconds <= 0 {
		c.Services.ChartCacheTTLSeconds = def.Services.ChartCacheTTLSeconds
	}
	if c.Services.TxTrackerIntervalSeconds <= 0 {
		c.Services.TxTrackerIntervalSeconds = def.Services.TxTrackerIntervalSeconds
	}
}

func (s ServicesSection) PriceTimeout() time.Duration {
	return time.Duration(s.PriceTimeoutSeconds) * time.Second
}

func (s ServicesSection) SpotPriceCacheTTL() time.Duration {
	return time.Duration(s.SpotPriceCacheTTLSeconds) * time.Second
}

func (s ServicesSection) ChartCacheTTL() time.Duration {
	return time.Duration(s.ChartCacheTTLSeconds) * time.Second
}

func (s ServicesSection) TxTrackerInterval() time.Duration {
	return time.Duration(s.TxTrackerIntervalSeconds) * time.Second
}

func (u UISection) MarketRefreshInterval() time.Duration {
	return time.Duration(u.MarketRefreshSeconds) * time.Second
}

func applyEnvOverrides(cfg *AppConfig) {
	if wcID := strings.TrimSpace(os.Getenv(EnvWCProjectID)); wcID != "" {
		cfg.WalletConnect.ProjectID = wcID
	}
}

func resolvePath(explicitPath, defaultDir string) string {
	if p := strings.TrimSpace(explicitPath); p != "" {
		return expandHome(p)
	}
	if envPath := strings.TrimSpace(os.Getenv(EnvConfigPath)); envPath != "" {
		return expandHome(envPath)
	}
	candidates := []string{
		DefaultFileName,
	}
	if defaultDir != "" {
		candidates = append(candidates, filepath.Join(defaultDir, DefaultFileName))
	}
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			return c
		}
	}
	return ""
}

func defaultDataDir() string {
	homeDir, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(homeDir) == "" {
		return ".dogwallet-native"
	}
	return filepath.Join(homeDir, ".dogwallet-native")
}

func expandHome(path string) string {
	if path == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			return home
		}
	}
	if strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, path[2:])
		}
	}
	return path
}
