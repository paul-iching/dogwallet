package vault

import (
	"strings"
	"testing"

	"dogwallet/internal/bitcoin"
	"dogwallet/internal/model"
)

func TestBitcoinPathsReopenAndExport(t *testing.T) {
	dir := t.TempDir()
	m, err := NewManager(dir)
	if err != nil {
		t.Fatal(err)
	}
	const pw = "test-only-password123"
	const next = "another-test-only-password123"
	acc, err := m.CreateFromMnemonic(strings.Repeat("abandon ", 11)+"about", pw)
	if err != nil {
		t.Fatal(err)
	}
	want := bitcoin.Addresses{
		bitcoin.Native:  "bc1qcr8te4kr609gcawutmrza0j4xv80jy8z306fyu",
		bitcoin.Taproot: "bc1p5cyxnuxmeuwuvkwfem96lqzszd02n6xdcjrs20cac6yqjjwudpxqkedrcr",
		bitcoin.Nested:  "37VucYSaXLCAsxYyAPfbSi9eh4iEcbShgf",
		bitcoin.Legacy:  "1LqBGSKuX5yYUonjxT5qGfpUsXKYYWeabA",
	}
	if acc.Bitcoin != want || acc.Addresses.BTC != want[bitcoin.Native] {
		t.Fatalf("unexpected public addresses: %v", acc.Bitcoin)
	}
	if err := m.ChangePassword(pw, next); err != nil {
		t.Fatal(err)
	}
	m, err = NewManager(dir)
	if err != nil {
		t.Fatal(err)
	}
	if m.GetAccounts()[0].Bitcoin != (bitcoin.Addresses{}) {
		t.Fatal("runtime addresses leaked into store")
	}
	if err := m.VerifyPassword(next); err != nil {
		t.Fatal(err)
	}
	if m.GetAccounts()[0].Bitcoin != want {
		t.Fatal("address mismatch after restart")
	}
	var imported string
	for i, addr := range want {
		err = m.WithAddressSecret(acc.ID, "BTC", next, addr, func(secret []byte) error {
			addresses, e := keyAddresses(string(secret))
			if e != nil || addresses[i] != addr {
				t.Fatal("wrong branch exported")
			}
			if bitcoin.Format(i) == bitcoin.Legacy {
				imported = string(secret)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	w, err := m.ImportPrivateKey("WIF", "BTC", imported, next)
	if err != nil || w.Bitcoin[bitcoin.Legacy] != want[bitcoin.Legacy] || w.Addresses.BTC == acc.Addresses.BTC {
		t.Fatalf("WIF import: %v", err)
	}
	for _, addr := range w.Bitcoin {
		if err = m.WithAddressSecret(w.ID, "BTC", next, addr, func(secret []byte) error {
			if string(secret) != imported {
				t.Fatal("incorrect WIF")
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	watch, err := m.ImportWatchWallet("watch", model.AccountAddresses{BTC: want[bitcoin.Taproot]}, next)
	if err != nil || len(watch.Bitcoin.List(watch.Addresses.BTC)) != 1 {
		t.Fatalf("watch import: %v", err)
	}
	for _, id := range []string{watch.ID, w.ID} {
		if m.WithAddressSecret(id, "BTC", next, want[bitcoin.Taproot], func([]byte) error { t.Fatal("unauthorized export"); return nil }) == nil {
			t.Fatal("expected rejection")
		}
	}
}
