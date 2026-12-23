package vault

import (
	"errors"
	"strings"

	"dogwallet/internal/model"
	"github.com/btcsuite/btcd/btcec/v2/schnorr"
	"github.com/btcsuite/btcd/btcutil"
	"github.com/btcsuite/btcd/btcutil/hdkeychain"
	"github.com/btcsuite/btcd/chaincfg"
	"github.com/btcsuite/btcd/txscript"
	"github.com/tyler-smith/go-bip39"
)

func btcPath(kind model.BTCAddressType) []uint32 {
	purpose := uint32(84)
	switch kind {
	case model.BTCLegacy:
		purpose = 44
	case model.BTCNested:
		purpose = 49
	case model.BTCTaproot:
		purpose = 86
	}
	return []uint32{hdkeychain.HardenedKeyStart + purpose, hdkeychain.HardenedKeyStart + 0, hdkeychain.HardenedKeyStart + 0, 0, 0}
}

func deriveBTCSetFromSeed(seed []byte) (model.AccountAddresses, string, error) {
	nativeWIF, err := deriveBTCWIF(seed, btcPath(model.BTCNative))
	if err != nil {
		return model.AccountAddresses{}, "", err
	}
	addrs := model.AccountAddresses{}
	for _, kind := range []model.BTCAddressType{model.BTCLegacy, model.BTCNested, model.BTCNative, model.BTCTaproot} {
		addr, err := deriveBTCAddress(seed, btcPath(kind), kind)
		if err != nil {
			return model.AccountAddresses{}, "", err
		}
		switch kind {
		case model.BTCLegacy:
			addrs.BTCLegacy = addr
		case model.BTCNested:
			addrs.BTCNested = addr
		case model.BTCNative:
			addrs.BTCNative = addr
			addrs.BTC = addr
		case model.BTCTaproot:
			addrs.BTCTaproot = addr
		}
	}
	return addrs, nativeWIF, nil
}

func deriveBTCWIF(seed []byte, path []uint32) (string, error) {
	master, err := hdkeychain.NewMaster(seed, &chaincfg.MainNetParams)
	if err != nil {
		return "", err
	}
	defer master.Zero()
	key := master
	for _, idx := range path {
		key, err = key.Derive(idx)
		if err != nil {
			return "", err
		}
	}
	ecPriv, err := key.ECPrivKey()
	if err != nil {
		return "", err
	}
	defer ecPriv.Zero()
	wif, err := btcutil.NewWIF(ecPriv, &chaincfg.MainNetParams, true)
	if err != nil {
		return "", err
	}
	return wif.String(), nil
}

func deriveBTCAddress(seed []byte, path []uint32, kind model.BTCAddressType) (string, error) {
	wifStr, err := deriveBTCWIF(seed, path)
	if err != nil {
		return "", err
	}
	addr, err := btcAddressFromWIF(wifStr, kind)
	if err != nil {
		return "", err
	}
	return addr, nil
}

func btcAddressFromWIF(wifStr string, kind model.BTCAddressType) (string, error) {
	wif, err := decodeMainnetCompressedWIF(wifStr)
	if err != nil {
		return "", err
	}
	defer wif.PrivKey.Zero()
	addr, err := bitcoinAddress(wif, kind)
	if err != nil {
		return "", err
	}
	return addr.EncodeAddress(), nil
}

func decodeMainnetCompressedWIF(wifStr string) (*btcutil.WIF, error) {
	wif, err := btcutil.DecodeWIF(wifStr)
	if err != nil {
		return nil, errors.New("无效的 Bitcoin WIF 私钥")
	}
	if wif.PrivKey == nil || !wif.IsForNet(&chaincfg.MainNetParams) || !wif.CompressPubKey {
		return nil, errors.New("需要 Bitcoin 主网压缩 WIF")
	}
	return wif, nil
}

func bitcoinAddress(wif *btcutil.WIF, kind model.BTCAddressType) (btcutil.Address, error) {
	net := &chaincfg.MainNetParams
	hash := btcutil.Hash160(wif.SerializePubKey())
	switch kind {
	case model.BTCLegacy:
		return btcutil.NewAddressPubKeyHash(hash, net)
	case model.BTCTaproot:
		pub := txscript.ComputeTaprootKeyNoScript(wif.PrivKey.PubKey())
		return btcutil.NewAddressTaproot(schnorr.SerializePubKey(pub), net)
	case model.BTCNative, model.BTCNested, "":
		native, err := btcutil.NewAddressWitnessPubKeyHash(hash, net)
		if err != nil {
			return nil, err
		}
		if kind == model.BTCNested {
			program, err := txscript.PayToAddrScript(native)
			if err != nil {
				return nil, err
			}
			return btcutil.NewAddressScriptHash(program, net)
		}
		return native, nil
	default:
		return nil, errors.New("不支持的 Bitcoin 地址类型")
	}
}

func btcAddressesFromWIF(wifStr string) (model.AccountAddresses, error) {
	wif, err := decodeMainnetCompressedWIF(wifStr)
	if err != nil {
		return model.AccountAddresses{}, err
	}
	defer wif.PrivKey.Zero()
	out := model.AccountAddresses{}
	for _, kind := range []model.BTCAddressType{model.BTCLegacy, model.BTCNested, model.BTCNative, model.BTCTaproot} {
		addr, err := bitcoinAddress(wif, kind)
		if err != nil {
			return model.AccountAddresses{}, err
		}
		s := addr.EncodeAddress()
		switch kind {
		case model.BTCLegacy:
			out.BTCLegacy = s
		case model.BTCNested:
			out.BTCNested = s
		case model.BTCNative:
			out.BTCNative = s
			out.BTC = s
		case model.BTCTaproot:
			out.BTCTaproot = s
		}
	}
	return out, nil
}

func (m *Manager) SetDefaultBTCAddressType(accountID string, kind model.BTCAddressType) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.data == nil {
		return errors.New("尚未初始化钱包")
	}
	switch kind {
	case model.BTCLegacy, model.BTCNested, model.BTCNative, model.BTCTaproot:
	default:
		return errors.New("不支持的 Bitcoin 地址类型")
	}
	for i := range m.data.Accounts {
		if m.data.Accounts[i].ID == accountID {
			m.data.Accounts[i].DefaultBTCAddressType = kind
			addr := m.data.Accounts[i].Addresses.BTCForType(kind)
			if addr != "" {
				m.data.Accounts[i].Addresses.BTC = addr
			}
			return m.saveAtomicLocked()
		}
	}
	return errors.New("账户不存在")
}

func (m *Manager) WithAddressSecret(accountID, chain, password, address string, fn func([]byte) error) error {
	if !strings.EqualFold(chain, "BTC") || strings.TrimSpace(address) == "" {
		return m.WithDecryptedSecret(accountID, chain, password, fn)
	}
	m.mu.Lock()
	secret, err := m.bitcoinSecretLocked(accountID, password, address)
	m.mu.Unlock()
	if err != nil {
		return err
	}
	defer clear(secret)
	return fn(secret)
}

func (m *Manager) bitcoinSecretLocked(accountID, password, address string) ([]byte, error) {
	if err := m.checkAndVerifyPasswordLocked(password); err != nil {
		return nil, err
	}
	acc, ok := m.accountByIDLocked(accountID)
	if !ok || acc.Type == model.AccountWatchOnly {
		return nil, ErrWatchOnlyNoSecret
	}
	kind, ok := btcKindForAddress(acc, address)
	if !ok {
		return nil, errIntegrity
	}
	if acc.Type == model.AccountMnemonic && kind != model.BTCNative && kind != "" {
		blob, ok := m.mnemonicBlobLocked(acc)
		if !ok {
			return nil, errIntegrity
		}
		words, err := DecryptData(blob, password)
		if err != nil {
			return nil, err
		}
		if !matchesPhrase(acc, words) {
			clear(words)
			return nil, errIntegrity
		}
		seed := bip39.NewSeed(string(words), "")
		clear(words)
		defer clear(seed)
		wif, err := deriveBTCWIF(seed, btcPath(kind))
		if err != nil {
			return nil, err
		}
		got, err := btcAddressFromWIF(wif, kind)
		if err != nil || got != address {
			return nil, errIntegrity
		}
		return []byte(wif), nil
	}
	blob, ok := m.data.BtcKeys[accountID]
	if !ok {
		return nil, errors.New("未找到该账户对应的私钥（可能为观察钱包）")
	}
	key, err := DecryptData(blob, password)
	if err != nil {
		return nil, err
	}
	if !matchesBitcoinKey(key, kind, address, acc.ActiveBTCAddress()) {
		clear(key)
		return nil, errIntegrity
	}
	return key, nil
}

func (m *Manager) mnemonicBlobLocked(acc model.AccountMeta) (model.EncryptedBlob, bool) {
	if acc.Type != model.AccountMnemonic {
		return model.EncryptedBlob{}, false
	}
	if m.data.Version >= 3 && m.data.Mnemonics != nil {
		blob, ok := m.data.Mnemonics[acc.ID]
		if ok {
			return blob, true
		}
	}
	if m.data.Mnemonic == nil {
		return model.EncryptedBlob{}, false
	}
	return *m.data.Mnemonic, true
}

func btcKindForAddress(acc model.AccountMeta, address string) (model.BTCAddressType, bool) {
	switch address {
	case acc.Addresses.BTCLegacy:
		return model.BTCLegacy, true
	case acc.Addresses.BTCNested:
		return model.BTCNested, true
	case acc.Addresses.BTCTaproot:
		return model.BTCTaproot, true
	case acc.Addresses.BTCNative, acc.Addresses.BTC:
		return model.BTCNative, true
	}
	return "", false
}

func matchesBitcoinKey(secret []byte, kind model.BTCAddressType, address, native string) bool {
	wif, err := decodeMainnetCompressedWIF(string(secret))
	if err != nil {
		return false
	}
	defer wif.PrivKey.Zero()
	nativeAddr, err := bitcoinAddress(wif, model.BTCNative)
	if err != nil {
		return false
	}
	if native != "" && nativeAddr.EncodeAddress() != native {
		return false
	}
	if kind == model.BTCNative || kind == "" {
		return address == nativeAddr.EncodeAddress()
	}
	a, err := bitcoinAddress(wif, kind)
	return err == nil && a.EncodeAddress() == address
}
