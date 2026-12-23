package vault

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"dogwallet/internal/model"

	"github.com/gofrs/flock"
)

func validNewPassword(password string) bool {
	return utf8.ValidString(password) && utf8.RuneCountInString(strings.TrimSpace(password)) >= 12
}
func (m *Manager) NeedsUpgrade() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.data != nil && m.data.Version == 1
}

var errIntegrity = errors.New("密钥库完整性校验失败，已阻止操作。请核对离线备份")
var errUpgrade = errors.New("请先在安全中心修改密码，将旧密钥库升级至 v2")

// The authenticated verifier covers all encrypted payloads and account identities.
// Names are display-only and may be renamed without entering the password.
func manifest(data *model.WalletStoreFile) []byte {
	snapshot := *data
	snapshot.PasswordVerify = model.EncryptedBlob{}
	snapshot.Accounts = append([]model.AccountMeta(nil), data.Accounts...)
	for i := range snapshot.Accounts {
		snapshot.Accounts[i].Name = ""
	}
	raw, _ := json.Marshal(snapshot)
	digest := sha256.Sum256(raw)
	return digest[:]
}

func (m *Manager) sealLocked(password string) error {
	old := m.data.PasswordVerify
	verifier, err := EncryptData(manifest(m.data), password)
	if err != nil {
		return err
	}
	m.data.PasswordVerify = verifier
	if err = m.saveAtomicLocked(); err != nil {
		m.data.PasswordVerify = old
	}
	return err
}

func matchesKey(acc model.AccountMeta, chain string, secret []byte) bool {
	addr, _, err := parseKey(chain, string(secret))
	if err != nil {
		return false
	}
	switch chain {
	case "ETH":
		return strings.EqualFold(addr.ETH, acc.Addresses.ETH)
	case "BTC":
		return addr.BTC == acc.Addresses.BTC
	case "SOL":
		return addr.SOL == acc.Addresses.SOL
	}
	return false
}

// Version 1 did not authenticate metadata. Check legacy addresses before showing
// them or sealing them into a new store. Old SOL keys may be independently random.
func validateLegacy(data *model.WalletStoreFile, password string) error {
	seen := map[string]bool{}
	keys := 0
	for _, acc := range data.Accounts {
		if acc.ID == "" || seen[acc.ID] {
			return errIntegrity
		}
		seen[acc.ID] = true
		if acc.Type == model.AccountWatchOnly {
			continue
		}
		if acc.Type != model.AccountPrivateKey && acc.Type != model.AccountMnemonic {
			return errIntegrity
		}
		n := 0
		for chain, addr := range map[string]string{"ETH": acc.Addresses.ETH, "BTC": acc.Addresses.BTC, "SOL": acc.Addresses.SOL} {
			if addr == "" {
				continue
			}
			blob := map[string]model.EncryptedBlob{"ETH": data.EthKeys[acc.ID], "BTC": data.BtcKeys[acc.ID], "SOL": data.SolKeys[acc.ID]}[chain]
			plain, err := DecryptData(blob, password)
			ok := err == nil && matchesKey(acc, chain, plain)
			clear(plain)
			if !ok {
				return errIntegrity
			}
			n++
			keys++
		}
		if n == 0 {
			return errIntegrity
		}
		if acc.Type == model.AccountMnemonic {
			if data.Mnemonic == nil {
				return errIntegrity
			}
			words, err := DecryptData(*data.Mnemonic, password)
			ok := err == nil && matchesPhrase(acc, words)
			clear(words)
			if !ok {
				return errIntegrity
			}
		}
	}
	if keys == 0 || keys != len(data.EthKeys)+len(data.BtcKeys)+len(data.SolKeys) {
		return errIntegrity
	}
	return nil
}

const maxStoreSize = 16 << 20

func readStore(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxStoreSize {
		return nil, errIntegrity
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	actual, err := f.Stat()
	if err != nil || !os.SameFile(info, actual) {
		return nil, errIntegrity
	}
	return io.ReadAll(io.LimitReader(f, maxStoreSize+1))
}

func (m *Manager) saveAtomicLocked() error {
	raw, err := json.MarshalIndent(m.data, "", "  ")
	if err != nil {
		return err
	}
	if len(raw) > maxStoreSize {
		return errIntegrity
	}
	lock := flock.New(m.storePath + ".lock")
	held, err := lock.TryLock()
	if err != nil || !held {
		return errors.New("密钥库正在使用或无法加锁，未保存")
	}
	defer lock.Unlock()
	current, err := readStore(m.storePath)
	if os.IsNotExist(err) {
		if m.revision != ([32]byte{}) {
			return errIntegrity
		}
	} else if err != nil || sha256.Sum256(current) != m.revision {
		return errors.New("密钥库已被其他进程修改，请重新打开钱包")
	}
	if err := writePrivate(m.storePath, raw); err != nil {
		return err
	}
	m.revision = sha256.Sum256(raw)
	return nil
}

func writePrivate(path string, raw []byte) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, ".wallet-write-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(raw); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = os.Rename(f.Name(), path); err != nil {
		return err
	}
	// Rename is the commit point. Directory sync is unavailable on some systems.
	if d, e := os.Open(dir); e == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}
