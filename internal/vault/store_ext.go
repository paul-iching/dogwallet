package vault

import (
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/btcsuite/btcd/btcutil"
	"github.com/btcsuite/btcd/chaincfg"
	ethcrypto "github.com/ethereum/go-ethereum/crypto"
	"github.com/gagliardetto/solana-go"
	"github.com/google/uuid"
	"dogwallet/internal/model"
)

func (m *Manager) ExportMnemonic(password string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if err := m.checkAndVerifyPasswordLocked(password); err != nil {
		return "", err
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
		defer clear(wif.PrivKey.Serialize())
		pubHash := btcutil.Hash160(wif.SerializePubKey())
		segwitAddr, err := btcutil.NewAddressWitnessPubKeyHash(pubHash, &chaincfg.MainNetParams)
		if err != nil {
			return model.AccountMeta{}, err
		}
		addrs.BTC = segwitAddr.EncodeAddress()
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
		pwdBlob, err := EncryptData([]byte("OK"), password)
		if err != nil {
			return model.AccountMeta{}, err
		}
		m.data = &model.WalletStoreFile{
			Version:        1,
			PasswordVerify: pwdBlob,
			EthKeys:        make(map[string]model.EncryptedBlob),
			BtcKeys:        make(map[string]model.EncryptedBlob),
			SolKeys:        make(map[string]model.EncryptedBlob),
		}
	} else {
		if err := m.checkAndVerifyPasswordLocked(password); err != nil {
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
		ID:        accID,
		Name:      name,
		Type:      model.AccountPrivateKey,
		Addresses: addrs,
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

	return meta, m.saveAtomicLocked()
}

func (m *Manager) ChangePassword(oldPassword, newPassword string) error {
	if len(newPassword) < 8 {
		return errors.New("新密码长度不能少于 8 位")
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if err := m.checkAndVerifyPasswordLocked(oldPassword); err != nil {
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

	m.data.PasswordVerify = newVerifyBlob
	m.data.Mnemonic = newMnemonicBlob
	m.data.EthKeys = newEthKeys
	m.data.BtcKeys = newBtcKeys
	m.data.SolKeys = newSolKeys

	return m.saveAtomicLocked()
}
