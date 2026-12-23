package vault

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestCreateFromMnemonicDoesNotOverwriteExistingWallet(t *testing.T) {
	dir := t.TempDir()
	mgr, err := NewManager(dir)
	if err != nil {
		t.Fatal(err)
	}
	mnem1, err := GenerateMnemonic12()
	if err != nil {
		t.Fatal(err)
	}
	acc1, err := mgr.CreateFromMnemonic(mnem1, "StrongPass123!")
	if err != nil {
		t.Fatal(err)
	}

	mnem2, err := GenerateMnemonic12()
	if err != nil {
		t.Fatal(err)
	}
	_, err = mgr.CreateFromMnemonic(mnem2, "StrongPass123!")
	if !errors.Is(err, ErrWalletExists) {
		t.Fatalf("expected ErrWalletExists, got %v", err)
	}

	exported, err := mgr.ExportMnemonic("StrongPass123!")
	if err != nil {
		t.Fatal(err)
	}
	if exported != mnem1 {
		t.Fatalf("existing mnemonic was overwritten")
	}
	if got := mgr.GetAccounts(); len(got) != 1 || got[0].ID != acc1.ID {
		t.Fatalf("accounts changed after rejected import: %+v", got)
	}
}

func TestCreateFromMnemonicSameSeedRecoversSameSOL(t *testing.T) {
	mnem, err := GenerateMnemonic12()
	if err != nil {
		t.Fatal(err)
	}

	mgrA, err := NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	accA, err := mgrA.CreateFromMnemonic(mnem, "StrongPass123!")
	if err != nil {
		t.Fatal(err)
	}

	mgrB, err := NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	accB, err := mgrB.CreateFromMnemonic(mnem, "StrongPass123!")
	if err != nil {
		t.Fatal(err)
	}

	if accA.Addresses.ETH != accB.Addresses.ETH {
		t.Fatalf("ETH mismatch: %s vs %s", accA.Addresses.ETH, accB.Addresses.ETH)
	}
	if accA.Addresses.BTC != accB.Addresses.BTC {
		t.Fatalf("BTC mismatch: %s vs %s", accA.Addresses.BTC, accB.Addresses.BTC)
	}
	if accA.Addresses.SOL == "" || accA.Addresses.SOL != accB.Addresses.SOL {
		t.Fatalf("SOL mismatch or empty: %s vs %s", accA.Addresses.SOL, accB.Addresses.SOL)
	}
}

func TestNewManagerFailsWhenStoreUnreadable(t *testing.T) {
	dir := t.TempDir()
	storePath := filepath.Join(dir, "wallet-store.json")
	if err := os.WriteFile(storePath, []byte("{not-json"), 0o000); err != nil {
		t.Fatal(err)
	}
	// 0o000 may still be readable as root; also cover corrupt JSON with readable file.
	_ = os.Chmod(storePath, 0o600)
	_, err := NewManager(dir)
	if err == nil {
		t.Fatal("expected error when wallet-store.json is corrupt")
	}
}
