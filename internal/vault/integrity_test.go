package vault

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dogwallet/internal/model"

	"github.com/ethereum/go-ethereum/crypto"
	"github.com/gagliardetto/solana-go"
	"github.com/tyler-smith/go-bip39"
	"golang.org/x/crypto/pbkdf2"
)

// Independent fixture using the original v1 file and cipher, not EncryptData.
func legacyBlob(t *testing.T, plain, pass string) model.EncryptedBlob {
	t.Helper()
	salt, nonce := make([]byte, 16), make([]byte, 12)
	rand.Read(salt)
	rand.Read(nonce)
	block, err := aes.NewCipher(pbkdf2.Key([]byte(pass), salt, 100000, 32, sha512.New))
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	return model.EncryptedBlob{Iterations: 100000, SaltHex: hex.EncodeToString(salt), NonceHex: hex.EncodeToString(nonce), CiphertextHex: hex.EncodeToString(gcm.Seal(nil, nonce, []byte(plain), nil))}
}

func TestLegacyMigrationAndIntegrity(t *testing.T) {
	const old = "test-old"
	const next = "long-new-test-password"
	dir := t.TempDir()
	key, err := crypto.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	secret := hex.EncodeToString(crypto.FromECDSA(key))
	addr := crypto.PubkeyToAddress(key.PublicKey).Hex()
	acc := model.AccountMeta{ID: "id", Name: "original", Type: model.AccountPrivateKey, Addresses: model.AccountAddresses{ETH: addr}}
	data := model.WalletStoreFile{Version: 1, PasswordVerify: legacyBlob(t, "OK", old), Accounts: []model.AccountMeta{acc}, EthKeys: map[string]model.EncryptedBlob{"id": legacyBlob(t, secret, old)}}
	raw, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "wallet-store.json")
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	open := func() *Manager {
		m, e := NewManager(dir)
		if e != nil {
			t.Fatal(e)
		}
		return m
	}
	m := open()
	if err = m.VerifyPassword(old); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(raw, after) {
		t.Fatal("v1 rewritten at unlock")
	}
	m.data.Accounts[0].Addresses.ETH = "0x" + strings.Repeat("1", 40)
	if !errors.Is(m.ChangePassword(old, next), errIntegrity) {
		t.Fatal("migrated an unbound key")
	}
	m = open()
	if err = m.ChangePassword(old, next); err != nil {
		t.Fatal(err)
	}
	stale := open()
	m = open()
	if m.data.Version != 2 || m.data.EthKeys["id"].KDF != argonProfile {
		t.Fatal("incorrect migration")
	}
	if got, e := m.ExportPrivateKey("id", "ETH", next); e != nil || got != secret {
		t.Fatal("migration changed key")
	}
	if err = m.RenameAccount("id", "current"); err != nil {
		t.Fatal(err)
	}
	if stale.VerifyPassword(next) == nil {
		t.Fatal("stale copy authorized")
	}
	if stale.RenameAccount("id", "stale") == nil || open().data.Accounts[0].Name != "current" {
		t.Fatal("stale write")
	}
	if err = open().VerifyPassword(next); err != nil {
		t.Fatal(err)
	}
	m.data.Accounts[0].Addresses.ETH = "0x" + strings.Repeat("2", 40)
	if !errors.Is(m.VerifyPassword(next), errIntegrity) {
		t.Fatal("accepted modified identity")
	}
	// Even a consistently sealed but misbound record must never reach a signer.
	m.data.PasswordVerify, err = EncryptData(manifest(m.data), next)
	if err != nil {
		t.Fatal(err)
	}
	err = m.WithDecryptedSecret("id", "ETH", next, func([]byte) error { t.Fatal("released wrong secret"); return nil })
	if err == nil {
		t.Fatal("accepted mismatched key")
	}
}

func TestRejectMalformedStore(t *testing.T) {
	b := legacyBlob(t, "OK", "old")
	for _, mutate := range []func(*model.EncryptedBlob){
		func(b *model.EncryptedBlob) { b.NonceHex = "00" },
		func(b *model.EncryptedBlob) { b.SaltHex = "00" },
		func(b *model.EncryptedBlob) { b.Iterations = 1 << 30 },
		func(b *model.EncryptedBlob) { b.KDF = "other" },
		func(b *model.EncryptedBlob) { b.CiphertextHex = "00" },
	} {
		bad := b
		mutate(&bad)
		if _, err := DecryptData(bad, "old"); err == nil {
			t.Fatal("accepted malformed cipher parameters")
		}
	}
	dir := t.TempDir()
	if err := os.Symlink(filepath.Join(dir, "missing"), filepath.Join(dir, "wallet-store.json")); err != nil {
		t.Skip(err)
	}
	if _, err := NewManager(dir); err == nil {
		t.Fatal("accepted symlink")
	}
}

func TestLegacyRandomSolanaSurvivesUpgrade(t *testing.T) {
	const pass = "legacy-pass"
	const next = "new-test-password"
	words, err := GenerateMnemonic12()
	if err != nil {
		t.Fatal(err)
	}
	seed := bip39.NewSeed(words, "")
	defer clear(seed)
	eth, ethKey, err := deriveETHFromSeed(seed)
	if err != nil {
		t.Fatal(err)
	}
	btc, btcKey, err := deriveBTCFromSeed(seed)
	if err != nil {
		t.Fatal(err)
	}
	sol := solana.NewWallet()
	addresses := model.AccountAddresses{ETH: eth, BTC: btc, SOL: sol.PublicKey().String()}
	mnemonic := legacyBlob(t, words, pass)
	data := model.WalletStoreFile{Version: 1, PasswordVerify: legacyBlob(t, "OK", pass), Mnemonic: &mnemonic,
		Accounts: []model.AccountMeta{{ID: "legacy", Name: "legacy", Type: model.AccountMnemonic, Addresses: addresses}},
		EthKeys:  map[string]model.EncryptedBlob{"legacy": legacyBlob(t, ethKey, pass)},
		BtcKeys:  map[string]model.EncryptedBlob{"legacy": legacyBlob(t, btcKey, pass)},
		SolKeys:  map[string]model.EncryptedBlob{"legacy": legacyBlob(t, sol.PrivateKey.String(), pass)}}
	raw, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err = os.WriteFile(filepath.Join(dir, "wallet-store.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	m, err := NewManager(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = m.ChangePassword(pass, next); err != nil {
		t.Fatal(err)
	}
	m, err = NewManager(dir)
	if err != nil {
		t.Fatal(err)
	}
	if m.NeedsUpgrade() || m.GetAccounts()[0].Addresses != addresses {
		t.Fatal("changed legacy identity")
	}
	for chain, want := range map[string]string{"ETH": ethKey, "BTC": btcKey, "SOL": sol.PrivateKey.String()} {
		if got, e := m.ExportPrivateKey("legacy", chain, next); e != nil || got != want {
			t.Fatalf("failed %s recovery", chain)
		}
	}
	if got, e := m.ExportMnemonic("legacy", next); e != nil || got != words {
		t.Fatal("mnemonic changed")
	}
}

func TestNewPasswordLengthCountsCharacters(t *testing.T) {
	if validNewPassword("短密码测试") || validNewPassword("             ") || !validNewPassword("longer-password") {
		t.Fatal("invalid new password check")
	}
}
