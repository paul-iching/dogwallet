package vault

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dogwallet/internal/model"
)

func TestV1UnlockRejectsTamperedETHAddress(t *testing.T) {
	dir := t.TempDir()
	mnem := mustMnemonic(t)
	if err := writeV1Store(dir, mnem, "oldpass12ab"); err != nil {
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
	sf.Accounts[0].Addresses.ETH = "0x000000000000000000000000000000000000dEaD"
	tampered, _ := json.MarshalIndent(sf, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "wallet-store.json"), tampered, 0o600); err != nil {
		t.Fatal(err)
	}
	mgr, err := NewManager(dir)
	if err != nil {
		t.Fatal(err)
	}
	err = mgr.VerifyPassword("oldpass12ab")
	if err == nil || !strings.Contains(err.Error(), "完整性") {
		t.Fatalf("expected integrity failure, got %v", err)
	}
}

func TestExportMnemonicBindsETHAndNativeBTC(t *testing.T) {
	mgr, err := NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mnem := mustMnemonic(t)
	acc, err := mgr.CreateFromMnemonic(mnem, "StrongPass123!")
	if err != nil {
		t.Fatal(err)
	}
	got, err := mgr.ExportMnemonicForAccount(acc.ID, "StrongPass123!")
	if err != nil || got != mnem {
		t.Fatalf("export mismatch %q %v", got, err)
	}
}

func TestDecryptDataRejectsOversizedCiphertext(t *testing.T) {
	blob := model.EncryptedBlob{
		KDF:           model.KDFArgon2id,
		SaltHex:       strings.Repeat("ab", 16),
		NonceHex:      strings.Repeat("cd", 12),
		CiphertextHex: strings.Repeat("ee", 5000),
		MemoryKiB:     8, TimeCost: 1, Parallelism: 1,
	}
	if _, err := DecryptData(blob, "StrongPass123!"); err == nil {
		t.Fatal("oversized ciphertext should be rejected")
	}
}

func TestImportedUncompressedWIFRejected(t *testing.T) {
	mgr, err := NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_, err = mgr.ImportPrivateKey("btc", "BTC", "5HueCGU8rMjxEXxiPuD5BDku4MkFqeZyd4dZ1jvhTVqvbTLvyTJ", "StrongPass123!")
	if err == nil {
		t.Fatal("uncompressed WIF should be rejected")
	}
}

func TestWithAddressSecretUsesTaprootBranch(t *testing.T) {
	mgr, err := NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mnem := mustMnemonic(t)
	acc, err := mgr.CreateFromMnemonic(mnem, "StrongPass123!")
	if err != nil {
		t.Fatal(err)
	}
	if acc.Addresses.BTCTaproot == "" || acc.Addresses.BTCTaproot == acc.Addresses.BTCNative {
		t.Fatalf("expected distinct taproot address, got %+v", acc.Addresses)
	}
	var nativeWIF, tapWIF string
	if err := mgr.WithDecryptedSecret(acc.ID, "BTC", "StrongPass123!", func(secret []byte) error {
		nativeWIF = string(append([]byte(nil), secret...))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := mgr.WithAddressSecret(acc.ID, "BTC", "StrongPass123!", acc.Addresses.BTCTaproot, func(secret []byte) error {
		tapWIF = string(append([]byte(nil), secret...))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if nativeWIF == "" || tapWIF == "" || nativeWIF == tapWIF {
		t.Fatalf("taproot signing key must differ from native WIF")
	}
}
