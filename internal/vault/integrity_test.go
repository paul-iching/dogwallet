package vault

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dogwallet/internal/model"
	"github.com/tyler-smith/go-bip39"
)

func TestCreateWalletUsesArgon2idAndRejectsShortPassword(t *testing.T) {
	mgr, err := NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mnem, err := GenerateMnemonic12()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.CreateFromMnemonic(mnem, "shortpass"); !errors.Is(err, ErrPasswordTooShort) {
		t.Fatalf("expected short password error, got %v", err)
	}
	acc, err := mgr.CreateFromMnemonic(mnem, "StrongPass123!")
	if err != nil {
		t.Fatal(err)
	}
	if mgr.Version() != 2 {
		t.Fatalf("new wallet should be v2, got %d", mgr.Version())
	}
	if acc.Addresses.BTCLegacy == "" || acc.Addresses.BTCNested == "" || acc.Addresses.BTCTaproot == "" || acc.Addresses.BTCNative == "" {
		t.Fatalf("expected four BTC address types: %+v", acc.Addresses)
	}
	if !isArgon2Blob(mgr.data.PasswordVerify) {
		t.Fatal("password verify blob should use argon2id")
	}
	if mgr.data.Integrity == nil {
		t.Fatal("v2 wallet must have integrity ciphertext")
	}
}

func TestV1UnlockDoesNotRewriteAndChangePasswordUpgrades(t *testing.T) {
	dir := t.TempDir()
	mnem := mustMnemonic(t)
	password := "oldpass12ab"
	if err := writeV1Store(dir, mnem, password); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(filepath.Join(dir, "wallet-store.json"))
	if err != nil {
		t.Fatal(err)
	}
	mgr, err := NewManager(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := mgr.VerifyPassword(password); err != nil {
		t.Fatalf("v1 unlock failed: %v", err)
	}
	after, err := os.ReadFile(filepath.Join(dir, "wallet-store.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("unlocking v1 must not rewrite the store")
	}
	if _, err := mgr.ImportWatchWallet("watch", model.AccountAddresses{ETH: "0xabc"}); !errors.Is(err, ErrUpgradeRequired) {
		t.Fatalf("v1 add account should require upgrade, got %v", err)
	}
	oldSOL := mgr.GetAccounts()[0].Addresses.SOL
	if err := mgr.ChangePassword(password, "NewPass456789"); err != nil {
		t.Fatal(err)
	}
	if mgr.Version() != 2 {
		t.Fatalf("change password should upgrade to v2, got %d", mgr.Version())
	}
	if err := mgr.VerifyPassword(password); err == nil {
		t.Fatal("old password should fail after upgrade")
	}
	if err := mgr.VerifyPassword("NewPass456789"); err != nil {
		t.Fatal(err)
	}
	if got := mgr.GetAccounts()[0].Addresses.SOL; got != oldSOL {
		t.Fatalf("SOL key/address must be preserved, %s vs %s", got, oldSOL)
	}
}

func TestSecondMnemonicRequiresConfirmThenWritesV3(t *testing.T) {
	mgr, err := NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m1 := mustMnemonic(t)
	if _, err := mgr.CreateFromMnemonic(m1, "StrongPass123!"); err != nil {
		t.Fatal(err)
	}
	m2 := mustMnemonic(t)
	for m2 == m1 {
		m2 = mustMnemonic(t)
	}
	if _, err := mgr.AddMnemonicAccount("Second", m2, "StrongPass123!", false); !errors.Is(err, ErrUpgradeConfirmationRequired) {
		t.Fatalf("expected confirm error, got %v", err)
	}
	if mgr.Version() != 2 {
		t.Fatal("failed confirm must keep v2")
	}
	acc2, err := mgr.AddMnemonicAccount("Second", m2, "StrongPass123!", true)
	if err != nil {
		t.Fatal(err)
	}
	if mgr.Version() != 3 {
		t.Fatalf("expected v3, got %d", mgr.Version())
	}
	got, err := mgr.ExportMnemonicForAccount(acc2.ID, "StrongPass123!")
	if err != nil || got != m2 {
		t.Fatalf("v3 export mismatch: %q %v", got, err)
	}
}

func TestIntegrityDetectsTamperedAddress(t *testing.T) {
	dir := t.TempDir()
	mgr, err := NewManager(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.CreateFromMnemonic(mustMnemonic(t), "StrongPass123!"); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "wallet-store.json"))
	if err != nil {
		t.Fatal(err)
	}
	var sf model.WalletStoreFile
	if err := json.Unmarshal(raw, &sf); err != nil {
		t.Fatal(err)
	}
	sf.Accounts[0].Addresses.ETH = "0xDEAD"
	tampered, _ := json.MarshalIndent(sf, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "wallet-store.json"), tampered, 0o600); err != nil {
		t.Fatal(err)
	}
	reopened, err := NewManager(dir)
	if err != nil {
		t.Fatal(err)
	}
	err = reopened.VerifyPassword("StrongPass123!")
	if err == nil || !strings.Contains(err.Error(), "完整性") {
		t.Fatalf("expected integrity failure, got %v", err)
	}
}

func writeV1Store(dir, mnemonic, password string) error {
	seed := bip39.NewSeed(mnemonic, "")
	ethAddr, ethPriv, err := deriveETHFromSeed(seed)
	if err != nil {
		return err
	}
	btcAddrs, btcWIF, err := deriveBTCSetFromSeed(seed)
	if err != nil {
		return err
	}
	solAddr, solPriv, err := deriveSOLFromSeed(seed)
	if err != nil {
		return err
	}
	verify, err := encryptPBKDF2([]byte("OK"), password)
	if err != nil {
		return err
	}
	mnemBlob, err := encryptPBKDF2([]byte(mnemonic), password)
	if err != nil {
		return err
	}
	ethBlob, err := encryptPBKDF2([]byte(ethPriv), password)
	if err != nil {
		return err
	}
	btcBlob, err := encryptPBKDF2([]byte(btcWIF), password)
	if err != nil {
		return err
	}
	solBlob, err := encryptPBKDF2([]byte(solPriv), password)
	if err != nil {
		return err
	}
	btcAddrs.ETH = ethAddr
	btcAddrs.SOL = solAddr
	store := model.WalletStoreFile{
		Version:        1,
		PasswordVerify: verify,
		Mnemonic:       &mnemBlob,
		Accounts: []model.AccountMeta{{
			ID:        "acc-v1",
			Name:      "Legacy",
			Type:      model.AccountMnemonic,
			Addresses: btcAddrs,
		}},
		EthKeys: map[string]model.EncryptedBlob{"acc-v1": ethBlob},
		BtcKeys: map[string]model.EncryptedBlob{"acc-v1": btcBlob},
		SolKeys: map[string]model.EncryptedBlob{"acc-v1": solBlob},
	}
	raw, err := json.MarshalIndent(store, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "wallet-store.json"), raw, 0o600)
}

func mustMnemonic(t *testing.T) string {
	t.Helper()
	m, err := GenerateMnemonic12()
	if err != nil {
		t.Fatal(err)
	}
	return m
}
