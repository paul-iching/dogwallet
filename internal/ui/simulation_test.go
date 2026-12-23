package ui

import (
	"testing"
	"time"

	"dogwallet/internal/model"
)

func TestPreflightTTL(t *testing.T) {
	acc := model.AccountMeta{ID: "a1"}
	p := &Preflight{
		Chain: "ETH", ChainID: 1, FromAccountID: "a1",
		ToAddress: "0x1", Amount: "1", ExpiresAt: time.Now().Add(PreflightTTL),
	}
	if !p.Valid(time.Now(), acc, "ETH", 1, "0x1", "1", "") {
		t.Fatal("fresh preflight should be valid")
	}
	if p.Valid(time.Now().Add(46*time.Second), acc, "ETH", 1, "0x1", "1", "") {
		t.Fatal("expired preflight should be invalid")
	}
	if p.Valid(time.Now(), acc, "ETH", 1, "", "1", "") {
		t.Fatal("empty recipient should be invalid")
	}
	if p.Valid(time.Now(), model.AccountMeta{ID: "a1", Type: model.AccountWatchOnly}, "ETH", 1, "0x1", "1", "") {
		t.Fatal("watch-only should be invalid")
	}
}

func TestPreflightTTLIs45Seconds(t *testing.T) {
	if PreflightTTL != 45*time.Second {
		t.Fatalf("TTL=%s", PreflightTTL)
	}
}

func TestLocalDraftSummaryIsNotAcceptable(t *testing.T) {
	if !IsLocalDraftSummary("链上预演通过（本地草稿）") {
		t.Fatal("legacy local-draft copy must be detected")
	}
	if IsLocalDraftSummary("eth_call 通过 · Gas 21000 · nonce 0 · chainId 1") {
		t.Fatal("real EVM summary must not be treated as draft")
	}
}

func TestGasWithinPreflightCap(t *testing.T) {
	if err := GasWithinPreflightCap(21000, 24150); err != nil {
		t.Fatal(err)
	}
	if err := GasWithinPreflightCap(30000, 24150); err == nil {
		t.Fatal("estimate above cap must stop broadcast")
	}
	if err := GasWithinPreflightCap(21000, 0); err == nil {
		t.Fatal("missing cap must stop broadcast")
	}
}

func TestFormatChainPreflightSummaries(t *testing.T) {
	evm := FormatEVMPreflight(24150, 4, 1)
	if IsLocalDraftSummary(evm) || evm == "" {
		t.Fatalf("evm summary=%q", evm)
	}
	btc := FormatBTCPreflight(2, 1500, 98000, 20)
	if IsLocalDraftSummary(btc) || btc == "" {
		t.Fatalf("btc summary=%q", btc)
	}
	sol := FormatSOLPreflight(5000)
	if IsLocalDraftSummary(sol) || sol == "" {
		t.Fatalf("sol summary=%q", sol)
	}
}
