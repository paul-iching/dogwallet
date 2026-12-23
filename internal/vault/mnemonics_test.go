package vault

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"

	"dogwallet/internal/bitcoin"
	"dogwallet/internal/model"

	"github.com/gofrs/flock"
	"github.com/tyler-smith/go-bip39"
)

func TestMultiplePhrasesMigrationAndBackup(t *testing.T) {
	const pass, updated = "temporary-test-password", "rotated-test-password"
	dir := t.TempDir()
	open := func() *Manager {
		t.Helper()
		m, err := NewManager(dir)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	m := open()
	first, err := GenerateMnemonic12()
	if err != nil {
		t.Fatal(err)
	}
	second, err := bip39.NewMnemonic(bytes.Repeat([]byte{42}, 32))
	if err != nil {
		t.Fatal(err)
	}
	a, err := m.CreateFromMnemonic(first, pass)
	if err != nil {
		t.Fatal(err)
	}
	if !m.RequiresPhraseUpgrade() {
		t.Fatal("v2 upgrade notice missing")
	}
	before := m.revision
	for _, tc := range []struct{ phrase, password string }{{"invalid words", pass}, {first, pass}, {second, "wrong password"}} {
		if _, err := m.ImportMnemonic("Rejected", tc.phrase, tc.password); err == nil {
			t.Fatal("bad import accepted")
		}
	}
	lock := flock.New(m.storePath + ".lock")
	if ok, err := lock.TryLock(); err != nil || !ok {
		t.Fatal("test lock failed")
	}
	_, err = m.ImportMnemonic("Busy", second, pass)
	if unlockErr := lock.Unlock(); unlockErr != nil {
		t.Fatal(unlockErr)
	}
	if err == nil || m.data.Version != 2 || len(m.data.Accounts) != 1 || len(m.data.EthKeys) != 1 || m.revision != before || open().revision != before {
		t.Fatal("failed migration changed original store")
	}
	b, err := m.ImportMnemonic("Second", strings.ReplaceAll(second, " ", "  \n"), pass)
	if err != nil {
		t.Fatal(err)
	}
	if a.Addresses == b.Addresses || m.data.Mnemonic != nil || len(m.data.Mnemonics) != 2 || m.data.Version != 3 || m.RequiresPhraseUpgrade() {
		t.Fatal("invalid multi-phrase store")
	}
	watch, err := m.ImportWatchWallet("View", model.AccountAddresses{ETH: a.Addresses.ETH}, pass)
	if err != nil {
		t.Fatal(err)
	}
	key, err := m.ImportPrivateKey("Single", "ETH", strings.Repeat("23", 32), pass)
	if err != nil {
		t.Fatal(err)
	}
	if err = m.ChangePassword(pass, updated); err != nil {
		t.Fatal(err)
	}
	m = open()
	if m.data.Version != 3 || m.VerifyPassword(pass) == nil || m.VerifyPassword(updated) != nil {
		t.Fatal("password rotation failed")
	}
	raw, err := os.ReadFile(m.storePath)
	if err != nil || bytes.Contains(raw, []byte(first)) || bytes.Contains(raw, []byte(second)) {
		t.Fatal("invalid storage of phrases")
	}
	for i, acc := range []model.AccountMeta{a, b} {
		if m.GetAccounts()[i] != acc {
			t.Fatal("account addresses changed after reopening")
		}
		phrase, err := m.ExportMnemonic(acc.ID, updated)
		if err != nil || phrase != []string{first, second}[i] {
			t.Fatal("wrong backup after reopening")
		}
		for _, chain := range []string{"ETH", "SOL", "BTC"} {
			if _, err := m.ExportPrivateKey(acc.ID, chain, updated); err != nil {
				t.Fatalf("%s: %v", chain, err)
			}
		}
		addr := acc.Bitcoin[bitcoin.Taproot]
		if err := m.WithAddressSecret(acc.ID, "BTC", updated, addr, func(secret []byte) error {
			addresses, e := keyAddresses(string(secret))
			if e != nil || addresses[bitcoin.Taproot] != addr {
				t.Fatal("wrong Taproot branch")
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{key.ID, watch.ID, "unknown"} {
		if words, err := m.ExportMnemonic(id, updated); err == nil || words != "" {
			t.Fatal("export authorized for wrong account type")
		}
	}
	if secret, err := m.ExportPrivateKey(key.ID, "ETH", updated); err != nil || secret != strings.Repeat("23", 32) {
		t.Fatal("private key lost after rotation")
	}
	m.data.Mnemonics[a.ID], m.data.Mnemonics[b.ID] = m.data.Mnemonics[b.ID], m.data.Mnemonics[a.ID]
	if !errors.Is(m.VerifyPassword(updated), errIntegrity) {
		t.Fatal("swapped encrypted phrases passed authentication")
	}
	// Even a consistently sealed record with the wrong account binding must fail.
	m.data.PasswordVerify, err = EncryptData(manifest(m.data), updated)
	if err != nil {
		t.Fatal(err)
	}
	if words, err := m.ExportMnemonic(a.ID, updated); !errors.Is(err, errIntegrity) || words != "" {
		t.Fatal("released another account's words")
	}
}

func TestMnemonicAfterPrivateKey(t *testing.T) {
	m, err := NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	const pass = "test-only-password"
	first, err := GenerateMnemonic12()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.ImportMnemonic("", first, pass); err == nil {
		t.Fatal("append created an empty wallet")
	}
	key, err := m.ImportPrivateKey("First", "ETH", strings.Repeat("12", 32), pass)
	if err != nil {
		t.Fatal(err)
	}
	if m.RequiresPhraseUpgrade() {
		t.Fatal("a private-key wallet needs no upgrade for its first phrase")
	}
	acc, err := m.ImportMnemonic("", first, pass)
	if err != nil || m.data.Version != 2 {
		t.Fatalf("first phrase: %v", err)
	}
	if words, err := m.ExportMnemonic(key.ID, pass); err == nil || words != "" {
		t.Fatal("phrase exposed to private-key account")
	}
	if words, err := m.ExportMnemonic(acc.ID, pass); err != nil || words != first {
		t.Fatal("missing v2 phrase")
	}
	for i := 0; i < 2; i++ {
		words, err := GenerateMnemonic12()
		if err != nil {
			t.Fatal(err)
		}
		if _, err = m.ImportMnemonic("", words, pass); err != nil {
			t.Fatal(err)
		}
	}
	if len(m.data.Mnemonics) != 3 || len(m.GetAccounts()) != 4 {
		t.Fatal("appending a third phrase lost accounts")
	}
	if words, err := m.ExportMnemonic(acc.ID, pass); err != nil || words != first {
		t.Fatal("v3 migration assigned phrase to the wrong account")
	}
}
