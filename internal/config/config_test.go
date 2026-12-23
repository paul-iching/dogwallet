package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultConfigValues(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.App.WindowWidth != 460 || cfg.App.WindowHeight != 760 {
		t.Fatalf("unexpected default window size: %dx%d", cfg.App.WindowWidth, cfg.App.WindowHeight)
	}
	if len(cfg.Networks.SolanaRPCs) == 0 || len(cfg.Networks.BTCMempoolAPIs) == 0 || len(cfg.Networks.EVMChains) == 0 {
		t.Fatal("expected non-empty default network configurations")
	}
	if cfg.Services.TxTrackerIntervalSeconds != 6 {
		t.Fatalf("expected default tracker interval 6s, got %d", cfg.Services.TxTrackerIntervalSeconds)
	}
}

func TestLoadPartialConfigAndEnvOverride(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	partial := `{
  "app": {
    "window_width": 520
  },
  "services": {
    "tx_tracker_interval_seconds": 12
  }
}`
	if err := os.WriteFile(cfgPath, []byte(partial), 0o600); err != nil {
		t.Fatalf("write config.json: %v", err)
	}

	t.Setenv(EnvWCProjectID, "env-project-id")
	cfg, loadedPath, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if loadedPath != cfgPath {
		t.Fatalf("expected loadedPath %q, got %q", cfgPath, loadedPath)
	}
	if cfg.App.WindowWidth != 520 {
		t.Fatalf("expected overridden window_width 520, got %d", cfg.App.WindowWidth)
	}
	if cfg.App.WindowHeight != 760 {
		t.Fatalf("expected default window_height 760, got %d", cfg.App.WindowHeight)
	}
	if cfg.Services.TxTrackerIntervalSeconds != 12 {
		t.Fatalf("expected overridden tx_tracker_interval_seconds 12, got %d", cfg.Services.TxTrackerIntervalSeconds)
	}
	if cfg.WalletConnect.ProjectID != "env-project-id" {
		t.Fatalf("expected env override for ProjectID, got %q", cfg.WalletConnect.ProjectID)
	}
}

func TestLoadExplicitMissingReturnsError(t *testing.T) {
	_, _, err := Load(filepath.Join(t.TempDir(), "does-not-exist.json"))
	if err == nil {
		t.Fatal("expected error when explicit config path does not exist")
	}
}

func TestSaveAndReload(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	cfg := DefaultConfig()
	cfg.UI.Language = "en-US"
	cfg.Services.CoinGeckoBaseURL = "https://example.com/api/v3/"

	if err := Save(cfgPath, cfg); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	loaded, _, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if loaded.UI.Language != "en-US" {
		t.Fatalf("expected language en-US, got %q", loaded.UI.Language)
	}
	if loaded.Services.CoinGeckoBaseURL != "https://example.com/api/v3" {
		t.Fatalf("expected trimmed CoinGeckoBaseURL, got %q", loaded.Services.CoinGeckoBaseURL)
	}
}

func TestRootConfigJSONIsValid(t *testing.T) {
	rootCfgPath := filepath.Join("..", "..", DefaultFileName)
	cfg, loadedPath, err := Load(rootCfgPath)
	if err != nil {
		t.Fatalf("Load root config.json failed: %v", err)
	}
	if loadedPath != rootCfgPath {
		t.Fatalf("expected loadedPath %q, got %q", rootCfgPath, loadedPath)
	}
	if len(cfg.Networks.EVMChains) < 3 {
		t.Fatalf("expected at least 3 EVM chains in root config.json, got %d", len(cfg.Networks.EVMChains))
	}
}

func TestThemeDefaultsAndFallback(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.UI.Theme != "dark_slate" {
		t.Fatal("unexpected default", cfg.UI.Theme)
	}
	for input, want := range map[string]string{"": "dark_slate", "forest_neon": "dark_slate", "unknown": "dark_slate", "light_clean": "light_clean"} {
		cfg.UI.Theme = input
		cfg.Normalize()
		if cfg.UI.Theme != want {
			t.Errorf("theme %q became %q, want %q", input, cfg.UI.Theme, want)
		}
	}
}
