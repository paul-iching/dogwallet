package vault

import (
	"errors"
	"maps"
	"strings"

	"dogwallet/internal/bitcoin"
	"dogwallet/internal/model"

	"github.com/tyler-smith/go-bip39"
)

// v1/v2 have one optional phrase. Only a second phrase needs the v3 format.
// Keep the old verifier byte-for-byte compatible until that import commits.
const multiPhraseVersion = 3

func validPhraseLayout(data *model.WalletStoreFile) bool {
	count := 0
	seen := make(map[string]bool, len(data.Accounts))
	for _, acc := range data.Accounts {
		if acc.ID == "" || seen[acc.ID] {
			return false
		}
		seen[acc.ID] = true
		if acc.Type != model.AccountMnemonic {
			continue
		}
		count++
		if data.Version == multiPhraseVersion {
			if _, ok := data.Mnemonics[acc.ID]; !ok {
				return false
			}
		}
	}
	if data.Version == multiPhraseVersion {
		return count >= 2 && data.Mnemonic == nil && len(data.Mnemonics) == count
	}
	return len(data.Mnemonics) == 0 && ((count == 0 && data.Mnemonic == nil) || (count == 1 && data.Mnemonic != nil))
}

func (m *Manager) RequiresPhraseUpgrade() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.data != nil && m.data.Version == 2 && m.data.Mnemonic != nil
}

func (m *Manager) phraseLocked(acc model.AccountMeta) (model.EncryptedBlob, bool) {
	if acc.Type != model.AccountMnemonic {
		return model.EncryptedBlob{}, false
	}
	if m.data.Version == multiPhraseVersion {
		blob, ok := m.data.Mnemonics[acc.ID]
		return blob, ok
	}
	if m.data.Mnemonic == nil {
		return model.EncryptedBlob{}, false
	}
	return *m.data.Mnemonic, true
}

// Build a detached copy so neither a rejected import nor a failed write
// changes any key material in the unlocked store.
func (m *Manager) nextStoreLocked(password string) (*model.WalletStoreFile, error) {
	next := model.WalletStoreFile{Version: 2}
	if m.data != nil {
		if err := m.checkAndVerifyPasswordLocked(password); err != nil {
			return nil, err
		}
		if m.data.Version == 1 {
			return nil, errUpgrade
		}
		next = *m.data
		next.Accounts = append([]model.AccountMeta(nil), m.data.Accounts...)
	} else if !validNewPassword(password) {
		return nil, errors.New("解锁密码长度不能少于 12 个字符")
	}
	next.EthKeys = cloneKeys(next.EthKeys)
	next.BtcKeys = cloneKeys(next.BtcKeys)
	next.SolKeys = cloneKeys(next.SolKeys)
	return &next, nil
}

func cloneKeys(src map[string]model.EncryptedBlob) map[string]model.EncryptedBlob {
	if src == nil {
		return make(map[string]model.EncryptedBlob)
	}
	return maps.Clone(src)
}

func (m *Manager) commitStoreLocked(next *model.WalletStoreFile, password string) error {
	if !validPhraseLayout(next) {
		return errIntegrity
	}
	previous := m.data
	m.data = next
	if err := m.sealLocked(password); err != nil {
		m.data = previous
		return err
	}
	return nil
}

func addPhrase(next *model.WalletStoreFile, id string, blob model.EncryptedBlob) {
	if next.Version == 2 && next.Mnemonic == nil {
		next.Mnemonic = &blob
		return
	}
	next.Mnemonics = cloneKeys(next.Mnemonics)
	if next.Version == 2 {
		for _, acc := range next.Accounts {
			if acc.Type == model.AccountMnemonic {
				next.Mnemonics[acc.ID] = *next.Mnemonic
				break
			}
		}
		next.Mnemonic = nil
		next.Version = multiPhraseVersion
	}
	next.Mnemonics[id] = blob
}

// ExportMnemonic always requires the selected account, even for a v2 store.
func (m *Manager) ExportMnemonic(accountID, password string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkAndVerifyPasswordLocked(password); err != nil {
		return "", err
	}
	for _, acc := range m.data.Accounts {
		if acc.ID != accountID {
			continue
		}
		blob, ok := m.phraseLocked(acc)
		if !ok {
			break
		}
		plain, err := DecryptData(blob, password)
		if err != nil {
			return "", err
		}
		defer clear(plain)
		if !matchesPhrase(acc, plain) {
			return "", errIntegrity
		}
		return string(plain), nil
	}
	return "", errors.New("该账户没有可导出的助记词")
}

// Historical SOL keys may be random. Bind the phrase to ETH and native BTC.
func matchesPhrase(acc model.AccountMeta, words []byte) bool {
	if !bip39.IsMnemonicValid(string(words)) {
		return false
	}
	seed := bip39.NewSeed(string(words), "")
	defer clear(seed)
	eth, _, ethErr := deriveETHFromSeed(seed)
	btc, _, btcErr := deriveBitcoin(seed, bitcoin.Native, false)
	return ethErr == nil && btcErr == nil && strings.EqualFold(eth, acc.Addresses.ETH) && btc == acc.Addresses.BTC
}
