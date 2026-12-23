package vault

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"dogwallet/internal/model"
	"github.com/btcsuite/btcd/btcutil"
	ethcrypto "github.com/ethereum/go-ethereum/crypto"
	"github.com/gagliardetto/solana-go"
	"github.com/google/uuid"
	"github.com/tyler-smith/go-bip39"
)

func (m *Manager) ExportMnemonic(password string) (string, error) {
	return m.ExportMnemonicForAccount("", password)
}

func (m *Manager) ExportMnemonicForAccount(accountID, password string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkAndVerifyPasswordLocked(password); err != nil {
		return "", err
	}
	if accountID != "" {
		acc, ok := m.accountByIDLocked(accountID)
		if !ok {
			return "", errors.New("账户不存在")
		}
		if acc.Type != model.AccountMnemonic {
			return "", errors.New("当前账户为私钥或观察模式，无助记词可导出")
		}
		if m.data.Version >= 3 && m.data.Mnemonics != nil {
			if blob, ok := m.data.Mnemonics[accountID]; ok {
				plain, err := DecryptData(blob, password)
				if err != nil {
					return "", err
				}
				defer clear(plain)
				return string(plain), nil
			}
		}
	}
	if m.data.Mnemonic == nil {
		return "", errors.New("当前钱包为私钥或观察模式，无助记词可导出")
	}
	plain, err := DecryptData(*m.data.Mnemonic, password)
	if err != nil {
		return "", err
	}
	defer clear(plain)
	return string(plain), nil
}

func (m *Manager) ExportPrivateKey(accountID, chain, password string) (string, error) {
	var exported string
	err := m.WithDecryptedSecret(accountID, strings.ToUpper(chain), password, func(secret []byte) error {
		exported = string(secret)
		return nil
	})
	return exported, err
}

func (m *Manager) ImportPrivateKey(name, chain, rawSecret, password string) (model.AccountMeta, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	chain = strings.ToUpper(strings.TrimSpace(chain))
	secretTrim := strings.TrimSpace(rawSecret)

	var addrs model.AccountAddresses
	var cleanSecret string

	switch chain {
	case "ETH":
		hexStr := strings.TrimPrefix(secretTrim, "0x")
		privBytes, err := hex.DecodeString(hexStr)
		if err != nil || len(privBytes) != 32 {
			return model.AccountMeta{}, errors.New("无效的 ETH 十六进制私钥")
		}
		defer clear(privBytes)
		ecKey, err := ethcrypto.ToECDSA(privBytes)
		if err != nil {
			return model.AccountMeta{}, err
		}
		addrs.ETH = ethcrypto.PubkeyToAddress(ecKey.PublicKey).Hex()
		cleanSecret = hexStr
	case "BTC":
		wif, err := btcutil.DecodeWIF(secretTrim)
		if err != nil {
			return model.AccountMeta{}, errors.New("无效的 Bitcoin WIF 私钥")
		}
		derived, err := btcAddressesFromWIF(wif.String())
		if err != nil {
			return model.AccountMeta{}, err
		}
		addrs = derived
		cleanSecret = wif.String()
	case "SOL":
		solKey, err := solana.PrivateKeyFromBase58(secretTrim)
		if err != nil {
			return model.AccountMeta{}, errors.New("无效的 Solana Base58 私钥")
		}
		defer clear(solKey)
		addrs.SOL = solKey.PublicKey().String()
		cleanSecret = solKey.String()
	default:
		return model.AccountMeta{}, fmt.Errorf("不支持导入该链私钥: %s", chain)
	}

	if m.data == nil {
		if err := validateNewPassword(password); err != nil {
			return model.AccountMeta{}, err
		}
		pwdBlob, err := EncryptData([]byte("OK"), password)
		if err != nil {
			return model.AccountMeta{}, err
		}
		m.data = &model.WalletStoreFile{
			Version:        2,
			PasswordVerify: pwdBlob,
			EthKeys:        make(map[string]model.EncryptedBlob),
			BtcKeys:        make(map[string]model.EncryptedBlob),
			SolKeys:        make(map[string]model.EncryptedBlob),
		}
	} else {
		if err := m.checkAndVerifyPasswordLocked(password); err != nil {
			return model.AccountMeta{}, err
		}
		if err := m.requireWritableVersionLocked(); err != nil {
			return model.AccountMeta{}, err
		}
	}

	encBlob, err := EncryptData([]byte(cleanSecret), password)
	if err != nil {
		return model.AccountMeta{}, err
	}
	if strings.TrimSpace(name) == "" {
		name = fmt.Sprintf("%s Imported #%d", chain, len(m.data.Accounts)+1)
	}
	accID := uuid.NewString()
	meta := model.AccountMeta{
		ID:                    accID,
		Name:                  name,
		Type:                  model.AccountPrivateKey,
		Addresses:             addrs,
		DefaultBTCAddressType: model.BTCNative,
	}
	m.data.Accounts = append(m.data.Accounts, meta)
	switch chain {
	case "ETH":
		m.data.EthKeys[accID] = encBlob
	case "BTC":
		m.data.BtcKeys[accID] = encBlob
	case "SOL":
		m.data.SolKeys[accID] = encBlob
	}
	if err := m.sealIntegrityLocked(password); err != nil {
		return model.AccountMeta{}, err
	}
	return meta, m.saveAtomicLocked()
}

func (m *Manager) AddMnemonicAccount(name, mnemonic, password string, upgradeConfirmed bool) (model.AccountMeta, error) {
	mnemonic = strings.TrimSpace(mnemonic)
	if !bip39.IsMnemonicValid(mnemonic) {
		return model.AccountMeta{}, errors.New("无效的 BIP-39 助记词")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.data == nil || len(m.data.Accounts) == 0 {
		m.mu.Unlock()
		acc, err := m.CreateFromMnemonic(mnemonic, password)
		m.mu.Lock()
		return acc, err
	}
	if err := m.checkAndVerifyPasswordLocked(password); err != nil {
		return model.AccountMeta{}, err
	}
	if err := m.requireWritableVersionLocked(); err != nil {
		return model.AccountMeta{}, err
	}

	existing, err := m.existingMnemonicPlainLocked(password)
	if err != nil {
		return model.AccountMeta{}, err
	}
	if existing != "" && existing != mnemonic {
		if m.data.Version < 3 && !upgradeConfirmed {
			return model.AccountMeta{}, ErrUpgradeConfirmationRequired
		}
	}

	seed := bip39.NewSeed(mnemonic, "")
	defer clear(seed)
	ethAddr, ethPrivHex, err := deriveETHFromSeed(seed)
	if err != nil {
		return model.AccountMeta{}, err
	}
	btcAddrs, btcWIF, err := deriveBTCSetFromSeed(seed)
	if err != nil {
		return model.AccountMeta{}, err
	}
	solAddr, solPrivB58, err := deriveSOLFromSeed(seed)
	if err != nil {
		return model.AccountMeta{}, err
	}
	ethBlob, err := EncryptData([]byte(ethPrivHex), password)
	if err != nil {
		return model.AccountMeta{}, err
	}
	btcBlob, err := EncryptData([]byte(btcWIF), password)
	if err != nil {
		return model.AccountMeta{}, err
	}
	solBlob, err := EncryptData([]byte(solPrivB58), password)
	if err != nil {
		return model.AccountMeta{}, err
	}
	mnemBlob, err := EncryptData([]byte(mnemonic), password)
	if err != nil {
		return model.AccountMeta{}, err
	}
	if strings.TrimSpace(name) == "" {
		name = fmt.Sprintf("Mnemonic #%d", len(m.data.Accounts)+1)
	}
	accID := uuid.NewString()
	btcAddrs.ETH = ethAddr
	btcAddrs.SOL = solAddr
	meta := model.AccountMeta{
		ID:                    accID,
		Name:                  name,
		Type:                  model.AccountMnemonic,
		Addresses:             btcAddrs,
		DefaultBTCAddressType: model.BTCNative,
	}

	backup, err := cloneStore(m.data)
	if err != nil {
		return model.AccountMeta{}, err
	}

	if existing != "" && existing != mnemonic {
		if m.data.Mnemonics == nil {
			m.data.Mnemonics = map[string]model.EncryptedBlob{}
		}
		if m.data.Mnemonic != nil {
			for _, a := range m.data.Accounts {
				if a.Type == model.AccountMnemonic {
					if _, ok := m.data.Mnemonics[a.ID]; !ok {
						m.data.Mnemonics[a.ID] = *m.data.Mnemonic
					}
				}
			}
		}
		m.data.Mnemonics[accID] = mnemBlob
		m.data.Version = 3
	} else if m.data.Mnemonic == nil {
		m.data.Mnemonic = &mnemBlob
	} else if m.data.Version >= 3 {
		if m.data.Mnemonics == nil {
			m.data.Mnemonics = map[string]model.EncryptedBlob{}
		}
		m.data.Mnemonics[accID] = mnemBlob
	}

	m.data.Accounts = append(m.data.Accounts, meta)
	m.data.EthKeys[accID] = ethBlob
	m.data.BtcKeys[accID] = btcBlob
	m.data.SolKeys[accID] = solBlob
	if err := m.sealIntegrityLocked(password); err != nil {
		m.data = backup
		return model.AccountMeta{}, err
	}
	if err := m.saveAtomicLocked(); err != nil {
		m.data = backup
		return model.AccountMeta{}, err
	}
	return meta, nil
}

func (m *Manager) existingMnemonicPlainLocked(password string) (string, error) {
	if m.data.Mnemonic == nil {
		return "", nil
	}
	plain, err := DecryptData(*m.data.Mnemonic, password)
	if err != nil {
		return "", err
	}
	defer clear(plain)
	return string(plain), nil
}

func (m *Manager) ChangePassword(oldPassword, newPassword string) error {
	if err := validateNewPassword(newPassword); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.checkAndVerifyPasswordLocked(oldPassword); err != nil {
		return err
	}
	backup, err := cloneStore(m.data)
	if err != nil {
		return err
	}

	newVerifyBlob, err := EncryptData([]byte("OK"), newPassword)
	if err != nil {
		return err
	}
	var newMnemonicBlob *model.EncryptedBlob
	if m.data.Mnemonic != nil {
		mnemPlain, err := DecryptData(*m.data.Mnemonic, oldPassword)
		if err != nil {
			return err
		}
		enc, err := EncryptData(mnemPlain, newPassword)
		clear(mnemPlain)
		if err != nil {
			return err
		}
		newMnemonicBlob = &enc
	}
	reencryptMap := func(src map[string]model.EncryptedBlob) (map[string]model.EncryptedBlob, error) {
		dst := make(map[string]model.EncryptedBlob, len(src))
		for id, blob := range src {
			plain, err := DecryptData(blob, oldPassword)
			if err != nil {
				return nil, err
			}
			enc, err := EncryptData(plain, newPassword)
			clear(plain)
			if err != nil {
				return nil, err
			}
			dst[id] = enc
		}
		return dst, nil
	}
	newEthKeys, err := reencryptMap(m.data.EthKeys)
	if err != nil {
		return err
	}
	newBtcKeys, err := reencryptMap(m.data.BtcKeys)
	if err != nil {
		return err
	}
	newSolKeys, err := reencryptMap(m.data.SolKeys)
	if err != nil {
		return err
	}
	var newMnemonics map[string]model.EncryptedBlob
	if len(m.data.Mnemonics) > 0 {
		newMnemonics, err = reencryptMap(m.data.Mnemonics)
		if err != nil {
			return err
		}
	}

	m.data.PasswordVerify = newVerifyBlob
	m.data.Mnemonic = newMnemonicBlob
	m.data.Mnemonics = newMnemonics
	m.data.EthKeys = newEthKeys
	m.data.BtcKeys = newBtcKeys
	m.data.SolKeys = newSolKeys
	if m.data.Version < 2 {
		m.data.Version = 2
	}
	if err := m.sealIntegrityLocked(newPassword); err != nil {
		m.data = backup
		return err
	}
	if err := m.saveAtomicLocked(); err != nil {
		m.data = backup
		return err
	}
	return nil
}

func (m *Manager) RenameAccount(accountID, name string) error {
	name = strings.TrimSpace(name)
	if n := len([]rune(name)); n < 1 || n > 24 {
		return errors.New("账户名称需为 1 至 24 个可显示字符")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.data.Accounts {
		if m.data.Accounts[i].ID == accountID {
			m.data.Accounts[i].Name = name
			return m.saveAtomicLocked()
		}
	}
	return errors.New("账户不存在")
}

func cloneStore(src *model.WalletStoreFile) (*model.WalletStoreFile, error) {
	if src == nil {
		return nil, nil
	}
	raw, err := json.Marshal(src)
	if err != nil {
		return nil, err
	}
	var dst model.WalletStoreFile
	if err := json.Unmarshal(raw, &dst); err != nil {
		return nil, err
	}
	return &dst, nil
}
