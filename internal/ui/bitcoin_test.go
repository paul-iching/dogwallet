package ui

import (
	"bytes"
	"context"
	"encoding/hex"
	"fmt"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"dogwallet/internal/bitcoin"
	"dogwallet/internal/chains/btc"
	"dogwallet/internal/infra"
	"dogwallet/internal/ui/pages"
	"dogwallet/internal/ui/theme"

	"github.com/btcsuite/btcd/btcutil"
	"github.com/btcsuite/btcd/chaincfg"
	"github.com/btcsuite/btcd/txscript"
	"github.com/btcsuite/btcd/wire"

	native "github.com/egoist/mygo/ui"
)

func bitcoinDemo() *WalletApp {
	a := testWallet()
	acc := &a.ActiveAccount
	acc.Name = "演示账户 · 请勿转账"
	acc.Bitcoin = bitcoin.Addresses{
		"bc1qcr8te4kr609gcawutmrza0j4xv80jy8z306fyu",
		"bc1p5cyxnuxmeuwuvkwfem96lqzszd02n6xdcjrs20cac6yqjjwudpxqkedrcr",
		"37VucYSaXLCAsxYyAPfbSi9eh4iEcbShgf",
		"1LqBGSKuX5yYUonjxT5qGfpUsXKYYWeabA",
	}
	acc.Addresses.BTC = acc.Bitcoin[0]
	a.Accounts[0] = *acc
	a.btcBalances = map[string]btc.AddressBalance{}
	for i, addr := range acc.Bitcoin {
		sats := []int64{3100000, 1200000, 700000, 0}[i]
		a.btcBalances[addr] = btc.AddressBalance{Total: sats, Confirmed: sats}

	}
	a.balanceTime = time.Now()
	a.NativeBal["BTC"] = 0.031
	a.selectNetwork("BTC")
	return a
}

func TestBitcoinPicker(t *testing.T) {
	a := bitcoinDemo()
	a.Page = "receive"
	tt := native.NewTester(a.Render, 360, 640)
	tt.Frame()
	for _, f := range []bitcoin.Format{bitcoin.Taproot, bitcoin.Nested, bitcoin.Legacy, bitcoin.Native} {
		if err := tt.Click("切换地址类型"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if err := tt.Click(f.Name()); err != nil {
			t.Fatalf("%v %v", err, tt.Texts())
		}
		tt.Frame()
		want := a.ActiveAccount.Bitcoin[f]
		if a.ActiveAccount.Addresses.BTC != want || !strings.Contains(strings.Join(tt.Texts(), ""), want) {
			t.Fatalf("address out of sync %v", tt.Texts())
		}
	}
	a.Page = "send"
	st := &a.SendState
	st.RecipientInput = "recipient"
	st.PasswordInput = "stale"
	st.quote = &simulation{}
	tt.Frame()
	if err := tt.Click("切换地址类型"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Taproot"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if st.quote != nil || st.PasswordInput != "" || st.RecipientInput != "recipient" || strings.Contains(strings.Join(tt.Texts(), ""), "0.031 BTC") || len(a.btcBalances) != 0 {
		t.Fatal("incorrect source state")
	}
	a.btcBalances = map[string]btc.AddressBalance{a.ActiveAccount.Addresses.BTC: {Total: 1200000, Confirmed: 1200000}}
	tt.Frame()
	if !strings.Contains(strings.Join(tt.Texts(), ""), "0.012 BTC") {
		t.Fatal("selected available balance missing")
	}
	st.review = &review{}
	if a.selectBitcoin(a.ActiveAccount.ID, a.ActiveAccount.Bitcoin[bitcoin.Legacy]) {
		t.Fatal("source changed during review")
	}
	st.review = nil
	a.Prefs.HideBalance = true
	tt.Frame()
	if strings.Contains(strings.Join(tt.Texts(), ""), "0.012") {
		t.Fatal("hidden balance visible")
	}
	a.Page = "security"
	a.SecurityState = pages.SecurityPageState{Section: pages.SecurityPrivateKey, Chain: "BTC", ExpireAtUnix: time.Now().Unix() + 30, RevealedSecret: "stale"}
	tt.Frame()
	if err := tt.Click("Legacy"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.SecurityState.RevealedSecret != "" || a.SecurityState.BitcoinAddress != a.ActiveAccount.Bitcoin[bitcoin.Legacy] {
		t.Fatal("stale export")
	}
}

func TestBitcoinBalanceSummary(t *testing.T) {
	a := bitcoinDemo()
	for _, f := range []bitcoin.Format{bitcoin.Native, bitcoin.Taproot, bitcoin.Nested, bitcoin.Legacy} {
		acc := a.ActiveAccount
		acc.Addresses.BTC = acc.Bitcoin[f]
		for _, fail := range []bool{false, true} {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.URL.Path != "/address/"+acc.Addresses.BTC+"/utxo" {
					t.Error("queried another format")
					http.NotFound(w, r)
					return
				}
				if fail {
					http.Error(w, "offline", 500)
					return
				}
				fmt.Fprintf(w, `[{"txid":"%064x","vout":0,"value":%d,"status":{"confirmed":true}},{"txid":"%064x","vout":1,"value":50,"status":{"confirmed":false}}]`, 1, a.btcBalances[acc.Addresses.BTC].Total, 2)
			}))
			a.btcCli = btc.NewMempoolClient(infra.NewRPCPool(), []string{server.URL})
			parts, total, err := a.bitcoinBalances(context.Background(), acc)
			server.Close()
			if calls.Load() != 1 {
				t.Fatal("query count", calls.Load())
			}
			if fail {
				if err == nil || total != 0 || len(parts) != 0 {
					t.Fatal("failed address shows balance")
				}
			} else {
				want := a.btcBalances[acc.Addresses.BTC].Total
				if err != nil || len(parts) != 1 || parts[acc.Addresses.BTC].Confirmed != want || total != float64(want+50)/1e8 {
					t.Fatalf("wrong balance %v %v %v", parts, total, err)
				}
			}
		}
	}
}

func TestBitcoinViews(t *testing.T) {
	a := bitcoinDemo()
	a.selectBitcoin(a.ActiveAccount.ID, a.ActiveAccount.Bitcoin[bitcoin.Taproot])
	a.btcBalances = map[string]btc.AddressBalance{a.ActiveAccount.Addresses.BTC: {Total: 1200000, Confirmed: 1200000}}
	a.NativeBal["BTC"] = 0.012
	a.balanceTime = time.Now()
	for _, page := range []string{"network", "receive", "send", "security"} {
		a.Page = page
		if page == "security" {
			a.SecurityState = pages.SecurityPageState{Section: pages.SecurityPrivateKey, Chain: "BTC"}
		}
		for _, pal := range a.themeMgr.AllThemes() {
			a.themeMgr.SetTheme(pal.ID)
			for _, width := range []int{360, 460} {
				height := 880
				if width == 360 {
					height = 640
				}
				tt := native.NewTester(a.Render, width, height)
				tt.Frame()
				if !strings.Contains(strings.Join(tt.Texts(), ""), "Taproot") {
					t.Fatalf("missing picker %s", page)
				}
				if dir := os.Getenv("WALLET_PREVIEWS"); dir != "" && pal.ID == theme.ThemeDarkSlate {
					f, err := os.Create(filepath.Join(dir, fmt.Sprintf("btc-%s-%d.png", page, width)))
					if err != nil {
						t.Fatal(err)
					}
					err = png.Encode(f, tt.Image())
					f.Close()
					if err != nil {
						t.Fatal(err)
					}
				}
			}
		}
	}
}

func TestBitcoinDuplicateWithinAddress(t *testing.T) {
	a := bitcoinDemo()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		row := fmt.Sprintf(`{"txid":"%064x","vout":0,"value":100,"status":{"confirmed":true}}`, 1)
		fmt.Fprint(w, "["+row+","+row+"]")
	}))
	defer server.Close()
	a.btcCli = btc.NewMempoolClient(infra.NewRPCPool(), []string{server.URL})
	parts, total, err := a.bitcoinBalances(context.Background(), a.ActiveAccount)
	if err == nil || total != 0 || len(parts) != 0 {
		t.Fatalf("duplicate UTXO accepted: %v %v %v", parts, total, err)
	}
}

func TestLegacyPreviewValidatesPreviousAmount(t *testing.T) {
	a := bitcoinDemo()
	a.selectBitcoin(a.ActiveAccount.ID, a.ActiveAccount.Bitcoin[bitcoin.Legacy])
	addr := a.ActiveAccount.Addresses.BTC
	decoded, err := btcutil.DecodeAddress(addr, &chaincfg.MainNetParams)
	if err != nil {
		t.Fatal(err)
	}
	script, err := txscript.PayToAddrScript(decoded)
	if err != nil {
		t.Fatal(err)
	}
	prev := wire.NewMsgTx(2)
	prev.AddTxIn(wire.NewTxIn(&wire.OutPoint{}, nil, nil))
	prev.AddTxOut(wire.NewTxOut(100000, script))
	var buf bytes.Buffer
	if err := prev.Serialize(&buf); err != nil {
		t.Fatal(err)
	}
	id := prev.TxHash().String()
	for _, amount := range []int64{100000, 90000} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/utxo") {
				fmt.Fprintf(w, `[{"txid":"%s","vout":0,"value":%d,"status":{"confirmed":true}}]`, id, amount)
				return
			}
			fmt.Fprint(w, hex.EncodeToString(buf.Bytes()))
		}))
		pool := infra.NewRPCPool()
		a.rpcPool = pool
		a.btcCli = btc.NewMempoolClient(pool, []string{server.URL})
		r := &review{chain: "BTC", source: addr, address: a.ActiveAccount.Bitcoin[bitcoin.Native], raw: "10000"}
		q, err := a.preview(context.Background(), r, a.ActiveAccount)
		server.Close()
		if amount == 100000 && (err != nil || q == nil || !q.legacyVerified) {
			t.Fatalf("valid legacy preview: %v", err)
		}
		if amount != 100000 && err == nil {
			t.Fatal("mismatched previous amount accepted")
		}
	}
}

func TestBitcoinReviewHasIndependentNetworkID(t *testing.T) {
	a := bitcoinDemo()
	a.SendState.Chain = "BTC"
	a.ActiveChainID = 8453
	if !a.reviewNetworkMatchesLocked(&review{chain: "BTC", chainID: 0}) || a.reviewNetworkMatchesLocked(&review{chain: "BTC", chainID: 8453}) {
		t.Fatal("BTC review depends on EVM network")
	}
}

func TestBitcoinDefaultSwitchAndRestore(t *testing.T) {
	a := bitcoinDemo()
	var err error
	dir := t.TempDir()
	a.cacheDB, err = infra.NewCacheDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	acc := a.ActiveAccount
	nativeAddr, taprootAddr := acc.Bitcoin[bitcoin.Native], acc.Bitcoin[bitcoin.Taproot]
	for _, tx := range []infra.TransactionRecord{
		{AccountID: acc.ID, Chain: "BTC", Hash: "native", Direction: "out", FromAddress: nativeAddr, AmountDisplay: "0.001 BTC", Status: "confirmed"},
		{AccountID: acc.ID, Chain: "BTC", Hash: "taproot", Direction: "out", FromAddress: taprootAddr, AmountDisplay: "0.002 BTC", Status: "confirmed"},
		{AccountID: acc.ID, Chain: "ETH", Hash: "eth", Direction: "out", AmountDisplay: "1 ETH", Status: "confirmed"},
	} {
		if err := a.cacheDB.UpsertTransaction(tx); err != nil {
			t.Fatal(err)
		}
	}
	a.reloadScopedHistoryLocked()
	tt := native.NewTester(a.Render, 460, 880)
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("%q: %v %v", label, err, tt.Texts())
		}
		tt.Frame()
	}
	text := strings.Join(tt.Texts(), " ")
	if strings.Contains(text, "Legacy") || strings.Contains(text, "Taproot") || !strings.Contains(text, "Native SegWit") {
		t.Fatal("default selector shows unselected types", text)
	}
	click("切换地址类型")
	if dir := os.Getenv("WALLET_PREVIEWS"); dir != "" {
		f, err := os.Create(filepath.Join(dir, "btc-default-picker.png"))
		if err != nil {
			t.Fatal(err)
		}
		err = png.Encode(f, tt.Image())
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	click("Taproot")
	if a.ActiveAccount.Addresses.BTC != taprootAddr || a.btcDefault != bitcoin.Native {
		t.Fatal("temporary selection")
	}
	if _, ok := a.NativeBal["BTC"]; ok {
		t.Fatal("old balance retained")
	}
	for _, tx := range a.HistoryView.Recent(50) {
		if tx.Hash == "native" {
			t.Fatal("old address history")
		}
	}
	click("设为默认")
	if a.btcDefault != bitcoin.Taproot {
		t.Fatal("default not saved")
	}
	click("切换地址类型")
	click("Legacy")
	if a.btcDefault != bitcoin.Taproot || a.ActiveAccount.Addresses.BTC != acc.Bitcoin[bitcoin.Legacy] {
		t.Fatal("temporary selection changed default")
	}
	// New database connection simulates a restarted wallet process.
	next := bitcoinDemo()
	next.cacheDB, err = infra.NewCacheDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	next.ActiveAccount = next.restoreBitcoinDefaultLocked(acc)
	if next.ActiveAccount.Addresses.BTC != taprootAddr || next.btcDefault != bitcoin.Taproot {
		t.Fatal("default not restored")
	}
	other := acc
	other.ID = "another-wallet"
	if got := next.restoreBitcoinDefaultLocked(other); got.Addresses.BTC != nativeAddr {
		t.Fatal("default leaked across accounts")
	}
	if acc.Addresses.BTC != nativeAddr {
		t.Fatal("vault address mutated")
	}
}

func TestBitcoinScopedPerformance(t *testing.T) {
	native, taproot := "native", "taproot"
	marks := []infra.Mark{
		{Time: 1, Items: map[string]infra.Holding{"BTC": {Balance: 99, Price: 10}, "SOL": {Balance: 2, Price: 5}}},
		{Time: 2, Items: map[string]infra.Holding{bitcoinMarkKey(native): {Balance: 1, Price: 10}, "SOL": {Balance: 2, Price: 5}}},
		{Time: 3, Items: map[string]infra.Holding{bitcoinMarkKey(taproot): {Balance: 5, Price: 11}, "SOL": {Balance: 2, Price: 6}}},
		{Time: 4, Items: map[string]infra.Holding{bitcoinMarkKey(native): {Balance: 1, Price: 12}, "SOL": {Balance: 2, Price: 7}}},
	}
	points := scopedPerformance(marks, "BTC", native)
	if len(points) != 2 || points[1].Value != 12 || points[1].Gain != 2 {
		t.Fatal(points)
	}
	points = scopedPerformance(marks, "", native)
	if len(points) != 2 || points[1].Value != 26 || points[1].Gain != 6 {
		t.Fatal(points)
	}
	points = scopedPerformance(marks, "SOL", taproot)
	if len(points) != 4 || points[3].Value != 14 {
		t.Fatal(points)
	}
}

func TestBitcoinSwitchCancelsOldAddressRequests(t *testing.T) {
	a := bitcoinDemo()
	a.ActiveAccount.Addresses.ETH = ""
	a.ActiveAccount.Addresses.SOL = ""
	var err error
	a.cacheDB, err = infra.NewCacheDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.NativeBal = map[string]float64{}
	oldAddr := a.ActiveAccount.Bitcoin[bitcoin.Native]
	nextAddr := a.ActiveAccount.Bitcoin[bitcoin.Taproot]
	started := make(chan struct{}, 2)
	release := make(chan struct{})
	var oldRequests, newRequests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		addr := strings.Split(r.URL.Path, "/")[2]
		value := int64(123000000)
		if addr == oldAddr {
			oldRequests.Add(1)
			started <- struct{}{}
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
		} else if addr == nextAddr {
			newRequests.Add(1)
			value = 2000000
		} else {
			t.Error("queried hidden address")
			http.NotFound(w, r)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/utxo") {
			fmt.Fprintf(w, `[{"txid":"%064x","vout":0,"value":%d,"status":{"confirmed":true}}]`, 1, value)
		} else {
			fmt.Fprintf(w, `[{"txid":"%064x","vin":[{"prevout":{"scriptpubkey_address":"peer","value":%d}}],"vout":[{"scriptpubkey_address":"%s","value":%d}],"status":{"confirmed":true,"block_time":123}}]`, value, value+100, addr, value)
		}
	}))
	defer server.Close()
	defer close(release)
	a.rpcPool = infra.NewRPCPool()
	a.btcCli = btc.NewMempoolClient(a.rpcPool, []string{server.URL})
	a.mu.Lock()
	a.refreshBalancesAsync(a.ActiveAccount)
	a.syncLocked()
	a.mu.Unlock()
	for range 2 {
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			t.Fatal("request did not start")
		}
	}
	if !a.selectBitcoin(a.ActiveAccount.ID, nextAddr) {
		t.Fatal("switch failed")
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		a.mu.Lock()
		done := !a.refreshing && !a.stats.syncing
		balance, ok := a.NativeBal["BTC"]
		a.mu.Unlock()
		if done {
			if !ok || balance != 0.02 {
				t.Fatal("old balance published", balance, ok)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("new scope did not finish")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if oldRequests.Load() != 2 || newRequests.Load() != 2 {
		t.Fatalf("requests %d %d", oldRequests.Load(), newRequests.Load())
	}
	txs := a.HistoryView.Recent(50)
	if len(txs) != 1 || txs[0].ToAddress != nextAddr || txs[0].AmountDisplay != "0.02 BTC" {
		t.Fatalf("stale history %+v", txs)
	}
}
