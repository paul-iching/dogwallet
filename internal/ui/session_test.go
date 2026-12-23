package ui

import (
	"testing"

	"dogwallet/internal/model"
)

func TestResolveAccountPrefersLastID(t *testing.T) {
	accounts := []model.AccountMeta{{ID: "a"}, {ID: "b"}, {ID: "c"}}
	got := ResolveAccount(accounts, "b")
	if got.ID != "b" {
		t.Fatalf("got %s", got.ID)
	}
	got = ResolveAccount(accounts, "missing")
	if got.ID != "a" {
		t.Fatalf("fallback got %s", got.ID)
	}
	if ResolveAccount(nil, "b").ID != "" {
		t.Fatal("empty list should yield zero account")
	}
}

func TestSenderAddressByChain(t *testing.T) {
	acc := model.AccountMeta{
		Addresses: model.AccountAddresses{ETH: "0xeth", BTC: "bc1q", SOL: "So1"},
	}
	if SenderAddress(acc, "ETH") != "0xeth" {
		t.Fatal("eth")
	}
	if SenderAddress(acc, "BTC") != "bc1q" {
		t.Fatal("btc")
	}
	if SenderAddress(acc, "SOL") != "So1" {
		t.Fatal("sol")
	}
}

func TestMaskDisplay(t *testing.T) {
	if MaskDisplay("1.23 ETH", true) != hiddenAmount {
		t.Fatal("hidden")
	}
	if MaskDisplay("1.23 ETH", false) != "1.23 ETH" {
		t.Fatal("visible")
	}
}

func TestIdleShouldLockCreateAndImport(t *testing.T) {
	if !IdleShouldLock(false, "create", 100, 5, 100+5*60) {
		t.Fatal("create mnemonic should lock")
	}
	if !IdleShouldLock(true, "dashboard", 100, 5, 100+5*60) {
		t.Fatal("unlocked idle should lock")
	}
	if IdleShouldLock(false, "welcome", 100, 5, 100+5*60) {
		t.Fatal("welcome should not lock")
	}
	if IdleShouldLock(true, "dashboard", 100, 5, 100+5*60-1) {
		t.Fatal("not yet idle")
	}
}

func TestBusyForWalletConnect(t *testing.T) {
	if !busyForWalletConnect(false, "dashboard", false, false) {
		t.Fatal("locked")
	}
	if !busyForWalletConnect(true, "send", false, false) {
		t.Fatal("send")
	}
	if busyForWalletConnect(true, "dashboard", false, false) {
		t.Fatal("idle dashboard should accept WC")
	}
}

func TestCanSignWalletConnect(t *testing.T) {
	if canSignWalletConnect(model.AccountMeta{Type: model.AccountWatchOnly, Addresses: model.AccountAddresses{ETH: "0x1"}}) {
		t.Fatal("watch-only")
	}
	if canSignWalletConnect(model.AccountMeta{Type: model.AccountMnemonic}) {
		t.Fatal("empty eth")
	}
	if !canSignWalletConnect(model.AccountMeta{Type: model.AccountMnemonic, Addresses: model.AccountAddresses{ETH: "0x1"}}) {
		t.Fatal("hd with eth")
	}
}

func TestEnabledEVMChainIDs(t *testing.T) {
	chains := []model.ChainConfig{
		{ChainID: 1, IsEnabled: true},
		{ChainID: 8453, IsEnabled: true},
		{ChainID: 56, IsEnabled: false},
	}
	ids := enabledEVMChainIDs(chains, 1)
	if len(ids) != 2 || ids[0] != 1 || ids[1] != 8453 {
		t.Fatalf("got %v", ids)
	}
}
