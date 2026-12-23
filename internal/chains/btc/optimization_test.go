package btc

import (
	"bytes"
	"context"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"dogwallet/internal/infra"

	"github.com/btcsuite/btcd/wire"
)

const nativeAddress = "bc1qcr8te4kr609gcawutmrza0j4xv80jy8z306fyu"
const legacyAddress = "1LqBGSKuX5yYUonjxT5qGfpUsXKYYWeabA"

func testCoins(n int, value int64) []UTXO {
	coins := make([]UTXO, n)
	for i := range coins {
		coins[i] = UTXO{TxID: fmt.Sprintf("%064x", i+1), ValueSats: value}
	}
	return coins
}

func TestCoinSelectionBoundaries(t *testing.T) {
	// Many equal inputs used to exhaust the recursive search before a smaller
	// exact coin was reached. The result must be independent of API ordering.
	inputs := testCoins(5000, 100000)
	inputs = append(inputs, UTXO{TxID: strings.Repeat("ab", 32), ValueSats: 51100})
	sel, err := SelectCoinsForAddress(inputs, 50000, 10, nativeAddress, nativeAddress)
	if err != nil || len(sel.Selected) != 1 || sel.ChangeSats != 0 || sel.FeeSats != 1100 {
		t.Fatalf("exact match: %+v %v", sel, err)
	}
	for i, j := 0, len(inputs)-1; i < j; i, j = i+1, j-1 {
		inputs[i], inputs[j] = inputs[j], inputs[i]
	}
	reversed, err := SelectCoinsForAddress(inputs, 50000, 10, nativeAddress, nativeAddress)
	if err != nil || !reflect.DeepEqual(sel, reversed) {
		t.Fatal("unstable selection")
	}
	dup := append(testCoins(2, 100000), UTXO{TxID: fmt.Sprintf("%064x", 1), ValueSats: 5000})
	if _, err := SelectCoinsForAddress(dup, 10000, 20, nativeAddress, nativeAddress); err == nil {
		t.Fatal("duplicate outpoint")
	}
	bad := []UTXO{{TxID: "not-a-hash", ValueSats: 100000}}
	if _, err := SelectCoinsForAddress(bad, 10000, 20, nativeAddress, nativeAddress); err == nil {
		t.Fatal("invalid outpoint")
	}
	if _, err := SelectCoinsForAddress(testCoins(5000, 2000), 8_000_000, 1, legacyAddress, nativeAddress); err == nil {
		t.Fatal("selected nonstandard oversized transaction")
	}
	// Large sets which cannot participate economically are discarded.
	dust := append(testCoins(5000, 1), UTXO{TxID: strings.Repeat("dd", 32), ValueSats: 50000})
	sel, err = SelectCoinsForAddress(dust, 20000, 20, nativeAddress, nativeAddress)
	if err != nil || len(sel.Selected) != 1 {
		t.Fatalf("dust handling: %v", err)
	}
}

func TestEstimateCompactSizeBoundary(t *testing.T) {
	source, _ := outputScript(nativeAddress)
	dest, _ := outputScript(legacyAddress)
	estimate, err := feeEstimator(source, dest)
	if err != nil {
		t.Fatal(err)
	}
	if estimate(253, 2)-estimate(252, 2) < 70 {
		t.Fatal("missing CompactSize growth")
	}
}

func BenchmarkSelectionLargeWallet(b *testing.B) {
	inputs := testCoins(5000, 100000)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := SelectCoinsForAddress(inputs, 50_000_000, 10, nativeAddress, nativeAddress); err != nil {
			b.Fatal(err)
		}
	}
}

func TestDecodeAddressSnapshot(t *testing.T) {
	id := strings.Repeat("ab", 32)
	entry := func(txid string, vout uint32, value int64, confirmed bool) string {
		return fmt.Sprintf(`{"txid":"%s","vout":%d,"value":%d,"status":{"confirmed":%t}}`, txid, vout, value, confirmed)
	}
	raw := "[" + entry(id, 0, 1000, true) + "," + entry(id, 1, 700, false) + "," + entry(id, 2, 0, true) + "]"
	got, err := decodeAddressSnapshot(strings.NewReader(raw))
	if err != nil || got.Balance != (AddressBalance{Total: 1700, Confirmed: 1000}) || len(got.Inputs) != 2 || len(got.ConfirmedInputs) != 1 {
		t.Fatalf("snapshot: %+v %v", got, err)
	}
	for _, bad := range []string{
		"null", raw + "[]", `[{"txid":"` + id + `","value":1000,"status":{"confirmed":true}}]`,
		`[{"txid":"` + id + `","vout":0,"status":{"confirmed":true}}]`,
		`[{"txid":"` + id + `","vout":0,"value":1000}]`,
		"[" + entry(id, 0, 500, true) + "," + entry(strings.ToUpper(id), 0, 600, true) + "]",
		"[" + entry(id, 1, maxSats, true) + "," + entry(id, 2, 1, false) + "]",
		"[" + entry(id, 0, -1, true) + "]",
	} {
		if _, err := decodeAddressSnapshot(strings.NewReader(bad)); err == nil {
			t.Errorf("accepted malformed response %s", bad)
		}
	}
	empty, err := decodeAddressSnapshot(strings.NewReader("[]"))
	if err != nil || empty.Balance.Total != 0 {
		t.Fatal("empty snapshot")
	}
}

func TestLegacyVerificationFetchesEachTransactionOnce(t *testing.T) {
	script, _ := outputScript(legacyAddress)
	prev := wire.NewMsgTx(2)
	prev.AddTxIn(wire.NewTxIn(&wire.OutPoint{}, nil, nil))
	prev.AddTxOut(wire.NewTxOut(1000, script))
	prev.AddTxOut(wire.NewTxOut(2000, script))
	var buf bytes.Buffer
	if err := prev.Serialize(&buf); err != nil {
		t.Fatal(err)
	}
	raw := hex.EncodeToString(buf.Bytes())
	id := prev.TxHash().String()
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path != "/tx/"+id+"/hex" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, raw)
	}))
	defer server.Close()
	client := NewMempoolClient(infra.NewRPCPool(), []string{server.URL})
	inputs := []UTXO{{id, 0, 1000}, {id, 1, 2000}}
	if err := client.VerifyLegacyInputs(context.Background(), legacyAddress, inputs); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatalf("duplicate requests: %d", calls.Load())
	}
	inputs[1].ValueSats = 1999
	if err := client.VerifyLegacyInputs(context.Background(), legacyAddress, inputs); err == nil {
		t.Fatal("approved false amount")
	}
}

func TestBroadcastBindsLocalTransactionID(t *testing.T) {
	tx := wire.NewMsgTx(2)
	tx.AddTxIn(wire.NewTxIn(&wire.OutPoint{}, nil, nil))
	script, _ := outputScript(nativeAddress)
	tx.AddTxOut(wire.NewTxOut(1000, script))
	var buf bytes.Buffer
	if err := tx.Serialize(&buf); err != nil {
		t.Fatal(err)
	}
	raw := hex.EncodeToString(buf.Bytes())
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		fmt.Fprint(w, strings.Repeat("ab", 32))
	}))
	defer server.Close()
	client := NewMempoolClient(infra.NewRPCPool(), []string{server.URL})
	if _, err := client.BroadcastTx(context.Background(), raw+"00"); err == nil || calls.Load() != 0 {
		t.Fatal("broadcast malformed transaction")
	}
	if _, err := client.BroadcastTx(context.Background(), raw); err == nil || calls.Load() != 1 {
		t.Fatal("accepted mismatched hash")
	}
}
