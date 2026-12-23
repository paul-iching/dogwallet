package vault

import (
	"crypto/ed25519"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"dogwallet/internal/model"

	"github.com/btcsuite/btcd/btcutil"
	"github.com/btcsuite/btcd/chaincfg"
	ethcrypto "github.com/ethereum/go-ethereum/crypto"
	"github.com/gagliardetto/solana-go"
	"github.com/google/uuid"
)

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
	addrs, cleanSecret, err := parseKey(chain, rawSecret)
	if err != nil {
		return model.AccountMeta{}, err
	}
	next, err := m.nextStoreLocked(password)
	if err != nil {
		return model.AccountMeta{}, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = fmt.Sprintf("%s Imported #%d", chain, len(next.Accounts)+1)
	}
	if err := validateNewAccount(next.Accounts, name, addrs, model.AccountPrivateKey); err != nil {
		return model.AccountMeta{}, err
	}
	encBlob, err := EncryptData([]byte(cleanSecret), password)
	if err != nil {
		return model.AccountMeta{}, err
	}

	accID := uuid.NewString()
	meta := model.AccountMeta{
		ID:        accID,
		Name:      name,
		Type:      model.AccountPrivateKey,
		Addresses: addrs,
	}

	if chain == "BTC" {
		meta.Bitcoin, err = keyAddresses(cleanSecret)
		if err != nil {
			return model.AccountMeta{}, err
		}
	}
	next.Accounts = append(next.Accounts, meta)
	switch chain {
	case "ETH":
		next.EthKeys[accID] = encBlob
	case "BTC":
		next.BtcKeys[accID] = encBlob
	case "SOL":
		next.SolKeys[accID] = encBlob
	}

	if err := m.commitStoreLocked(next, password); err != nil {
		return model.AccountMeta{}, err
	}
	return meta, nil
}

func (m *Manager) ChangePassword(oldPassword, newPassword string) error {
	if !validNewPassword(newPassword) {
		return errors.New("新密码长度不能少于 12 个字符")
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if err := m.checkAndVerifyPasswordLocked(oldPassword); err != nil {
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

	newPhrases, err := reencryptMap(m.data.Mnemonics)
	if err != nil {
		return err
	}
	next := *m.data
	if next.Version == 1 {
		next.Version = 2
	}
	next.Mnemonics = newPhrases
	next.Mnemonic = newMnemonicBlob
	next.EthKeys = newEthKeys
	next.BtcKeys = newBtcKeys
	next.SolKeys = newSolKeys
	return m.commitStoreLocked(&next, newPassword)
}

func validateNewAccount(accounts []model.AccountMeta, name string, addresses model.AccountAddresses, kind model.AccountType) error {
	if err := validateAccountName(name); err != nil {
		return err
	}
	for _, acc := range accounts {
		if strings.EqualFold(name, acc.Name) {
			return errors.New("账户名称已存在")
		}
		if acc.Type != kind {
			continue
		}
		// An old phrase account can have an independently generated SOL key.
		samePhrase := kind == model.AccountMnemonic && strings.EqualFold(acc.Addresses.ETH, addresses.ETH) && acc.Addresses.BTC == addresses.BTC
		if acc.Addresses == addresses || samePhrase {
			return errors.New("该地址已存在，请直接切换账户")
		}
	}
	return nil
}

func validateAccountName(name string) error {
	if name == "" || len([]rune(name)) > 24 || strings.IndexFunc(name, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
		return errors.New("账户名称需要 1 至 24 个可显示字符")
	}
	return nil
}

// RenameAccount updates display metadata only. Account IDs and encrypted keys stay unchanged.
func (m *Manager) RenameAccount(id, name string) error {
	name = strings.TrimSpace(name)
	if err := validateAccountName(name); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.data == nil {
		return errors.New("钱包尚未初始化")
	}
	index := -1
	for i, acc := range m.data.Accounts {
		if acc.ID == id {
			index = i
		} else if strings.EqualFold(name, acc.Name) {
			return errors.New("账户名称已存在")
		}
	}
	if index < 0 {
		return errors.New("账户不存在")
	}
	prev := m.data.Accounts[index].Name
	if prev == name {
		return nil
	}
	m.data.Accounts[index].Name = name
	if err := m.saveAtomicLocked(); err != nil {
		m.data.Accounts[index].Name = prev
		return err
	}
	return nil
}

func parseKey(chain, rawSecret string) (model.AccountAddresses, string, error) {
	chain = strings.ToUpper(strings.TrimSpace(chain))
	secretTrim := strings.TrimSpace(rawSecret)

	var addrs model.AccountAddresses
	var cleanSecret string

	switch chain {
	case "ETH":
		hexStr := strings.TrimPrefix(secretTrim, "0x")
		privBytes, err := hex.DecodeString(hexStr)
		if err != nil || len(privBytes) != 32 {
			return addrs, "", errors.New("无效的 ETH 十六进制私钥")
		}
		defer clear(privBytes)
		ecKey, err := ethcrypto.ToECDSA(privBytes)
		if err != nil {
			return addrs, "", err
		}
		addrs.ETH = ethcrypto.PubkeyToAddress(ecKey.PublicKey).Hex()
		cleanSecret = hexStr

	case "BTC":
		wif, err := btcutil.DecodeWIF(secretTrim)
		if err != nil {
			return addrs, "", errors.New("无效的 Bitcoin WIF 私钥")
		}
		defer wif.PrivKey.Zero()
		if !wif.IsForNet(&chaincfg.MainNetParams) || !wif.CompressPubKey {
			return addrs, "", errors.New("仅支持主网压缩公钥 WIF")
		}
		pubHash := btcutil.Hash160(wif.SerializePubKey())
		segwitAddr, err := btcutil.NewAddressWitnessPubKeyHash(pubHash, &chaincfg.MainNetParams)
		if err != nil {
			return addrs, "", err
		}
		addrs.BTC = segwitAddr.EncodeAddress()
		cleanSecret = wif.String()

	case "SOL":
		solKey, err := solana.PrivateKeyFromBase58(secretTrim)
		if err != nil {
			return addrs, "", errors.New("无效的 Solana Base58 私钥")
		}
		defer clear(solKey)
		if len(solKey) != ed25519.PrivateKeySize {
			return addrs, "", errIntegrity
		}
		derived := ed25519.NewKeyFromSeed(solKey[:ed25519.SeedSize])
		defer clear(derived)
		if subtle.ConstantTimeCompare(derived, solKey) != 1 {
			return addrs, "", errors.New("Solana 私钥与公钥不一致")
		}
		addrs.SOL = solKey.PublicKey().String()
		cleanSecret = solKey.String()

	default:
		return addrs, "", fmt.Errorf("不支持导入该链私钥: %s", chain)
	}

	return addrs, cleanSecret, nil
}
