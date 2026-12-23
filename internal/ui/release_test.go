package ui

import (
	"math/big"
	"slices"
	"strings"
	"testing"
	"time"

	"dogwallet/internal/chains/btc"
	"dogwallet/internal/chains/sol"
	"dogwallet/internal/model"
	"dogwallet/internal/ui/pages"
	"dogwallet/internal/wc"

	native "github.com/egoist/mygo/ui"
)

func TestReviewAmountsAndAcknowledgement(t *testing.T) {
	for _, x := range []struct {
		chain, raw, fee, total string
		q                      simulation
	}{
		{"ETH", "1000000000000000000", "0.000021 ETH", "1.000021 ETH", simulation{gas: 21000, cap: big.NewInt(1000000000)}},
		{"SOL", "1000000000", "0.000005 SOL", "1.000005 SOL", simulation{plan: &sol.Plan{Fee: 5000}}},
		{"BTC", "100000000", "0.00001 BTC", "1.00001 BTC", simulation{selection: &btc.CoinSelectionResult{FeeSats: 1000}}},
	} {
		r := review{chain: x.chain, nativeSymbol: x.chain, raw: x.raw}
		fee, total := costs(&r, &x.q)
		if !strings.HasSuffix(fee, x.fee) || !strings.HasSuffix(total, x.total) {
			t.Error(fee, total)
		}
		r.contract = "example"
		if _, total := costs(&r, &x.q); total != "" {
			t.Error("mixed units")
		}
	}
	a := testWallet()
	a.Page = "send"
	r := &review{contact: "saved", chain: "ETH", nativeSymbol: "ETH", account: "demo", chainID: 1, display: "1 ETH", address: a.ActiveAccount.Addresses.ETH, raw: "1000000000000000000"}
	q := &simulation{summary: "通过", expires: time.Now().Add(45 * time.Second), gas: 21000, cap: big.NewInt(10)}
	a.SendState = SendFormState{Chain: "ETH", review: r, quote: q, PasswordInput: "test"}
	a.executeSendAsync(nil, a.ActiveAccount)
	if a.SendState.Submitting || a.SendState.PasswordInput != "" {
		t.Fatal("unacknowledged risk")
	}
	a.SendState.ErrorMsg = ""
	tt := native.NewTester(a.Render, 460, 760)
	tt.Frame()
	if slices.Contains(tt.Texts(), "确认并发送") {
		t.Fatal("premature signing")
	}
	if err := tt.Click("我已核对网络、地址和风险"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !slices.Contains(tt.Texts(), "确认并发送") {
		t.Fatal("no confirmation")
	}
	q.expires = time.Now().Add(-time.Second)
	a.SendState.PasswordInput = "test"
	tt.Frame()
	if slices.Contains(tt.Texts(), "确认并发送") || a.SendState.PasswordInput != "" {
		t.Fatal("expired review")
	}
}
func TestNetworkDraftAndPriceScope(t *testing.T) {
	a := testWallet()
	a.Chains = append(a.Chains, model.ChainConfig{ChainID: 8453, NativeSymbol: "ETH", Decimals: 18, Name: "Base", IsEnabled: true}, model.ChainConfig{ChainID: 123, NativeSymbol: "ETH", Name: "Custom", Decimals: 18, IsEnabled: true})
	a.NativeBal["evm_123"] = 1000000
	for _, asset := range a.portfolioLocked().Assets {
		if asset.Key == "evm_123" && asset.Price != 0 {
			t.Fatal("ticker collision")
		}
	}
	a.quoteTime = time.Now().Add(-10 * time.Minute)
	tt := native.NewTester(a.Render, 360, 640)
	tt.Frame()
	if !slices.Contains(tt.Texts(), "报价已过期，暂不计价") || slices.Contains(tt.Texts(), "$12,480.00") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("发送"); err != nil {
		t.Fatal(err)
	}
	a.SendState.AmountInput = "1"
	a.SendState.RecipientInput = "draft"
	tt.Frame()
	if err := tt.Click("Base"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.ActiveChainID != 8453 || a.SendState.RecipientInput != "" || a.SendState.AmountInput != "" {
		t.Fatal("network retained draft")
	}
}
func TestInactiveWindowLocksBeforeInput(t *testing.T) {
	a := testWallet()
	a.Prefs.AutoLockMinutes = 1
	a.LastActivity.Store(time.Now().Add(-2 * time.Minute).Unix())
	a.SecurityState.RevealedSecret = "test placeholder"
	a.SendState = SendFormState{PasswordInput: "test", Submitting: true, review: &review{}, quote: &simulation{}}
	a.ImportState.SecretText = "test"
	a.CreateState.Mnemonic = "test"
	a.WCState.PendingSignReq = &wc.SignRequestEvent{}
	tt := native.NewTester(a.Render, 460, 760)
	tt.Frame()
	if a.SendState.Submitting || a.SendState.review != nil || a.SendState.PasswordInput != "" || a.CreateState.Mnemonic != "" || a.ImportState.SecretText != "" || a.Unlocked || a.Page != "unlock" || a.WCState.PendingSignReq != nil || a.SecurityState.RevealedSecret != "" || len(a.HistoryView.Recent(1)) > 0 {
		t.Fatal("stale unlocked content")
	}
}
func TestHomeTabIsolation(t *testing.T) {
	a := testWallet()
	tt := native.NewTester(a.Render, 460, 760)
	tt.Frame()
	if err := tt.Click("最近交易"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.homeTab != pages.Activity || !slices.Contains(tt.Texts(), "0.04 ETH") {
		t.Fatal("activity unavailable")
	}
	if err := tt.Click("0.04 ETH"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.Page != "history" || !slices.Contains(tt.Texts(), "交易哈希") {
		t.Fatal("detail not focused")
	}
}
