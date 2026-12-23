package vault

import (
	"errors"

	"dogwallet/internal/model"
	"github.com/btcsuite/btcd/btcutil"
	"github.com/btcsuite/btcd/btcutil/hdkeychain"
	"github.com/btcsuite/btcd/chaincfg"
	"github.com/btcsuite/btcd/txscript"
)

func deriveBTCSetFromSeed(seed []byte) (model.AccountAddresses, string, error) {
	wif, err := deriveBTCWIF(seed, []uint32{
		hdkeychain.HardenedKeyStart + 84, hdkeychain.HardenedKeyStart + 0, hdkeychain.HardenedKeyStart + 0, 0, 0,
	})
	if err != nil {
		return model.AccountAddresses{}, "", err
	}
	addrs, err := btcAddressesFromWIF(wif)
	if err != nil {
		return model.AccountAddresses{}, "", err
	}
	legacy, err := deriveBTCAddress(seed, []uint32{
		hdkeychain.HardenedKeyStart + 44, hdkeychain.HardenedKeyStart + 0, hdkeychain.HardenedKeyStart + 0, 0, 0,
	}, model.BTCLegacy)
	if err != nil {
		return model.AccountAddresses{}, "", err
	}
	nested, err := deriveBTCAddress(seed, []uint32{
		hdkeychain.HardenedKeyStart + 49, hdkeychain.HardenedKeyStart + 0, hdkeychain.HardenedKeyStart + 0, 0, 0,
	}, model.BTCNested)
	if err != nil {
		return model.AccountAddresses{}, "", err
	}
	taproot, err := deriveBTCAddress(seed, []uint32{
		hdkeychain.HardenedKeyStart + 86, hdkeychain.HardenedKeyStart + 0, hdkeychain.HardenedKeyStart + 0, 0, 0,
	}, model.BTCTaproot)
	if err != nil {
		return model.AccountAddresses{}, "", err
	}
	addrs.BTCLegacy = legacy
	addrs.BTCNested = nested
	addrs.BTCTaproot = taproot
	addrs.BTC = addrs.BTCNative
	return addrs, wif, nil
}

func deriveBTCWIF(seed []byte, path []uint32) (string, error) {
	master, err := hdkeychain.NewMaster(seed, &chaincfg.MainNetParams)
	if err != nil {
		return "", err
	}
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
	addrs, err := btcAddressesFromWIF(wifStr)
	if err != nil {
		return "", err
	}
	return addrs.BTCForType(kind), nil
}

func btcAddressesFromWIF(wifStr string) (model.AccountAddresses, error) {
	wif, err := btcutil.DecodeWIF(wifStr)
	if err != nil {
		return model.AccountAddresses{}, err
	}
	params := &chaincfg.MainNetParams
	pub := wif.SerializePubKey()
	pubHash := btcutil.Hash160(pub)

	legacy, err := btcutil.NewAddressPubKeyHash(pubHash, params)
	if err != nil {
		return model.AccountAddresses{}, err
	}
	native, err := btcutil.NewAddressWitnessPubKeyHash(pubHash, params)
	if err != nil {
		return model.AccountAddresses{}, err
	}
	witnessScript, err := txscript.PayToAddrScript(native)
	if err != nil {
		return model.AccountAddresses{}, err
	}
	nested, err := btcutil.NewAddressScriptHash(witnessScript, params)
	if err != nil {
		return model.AccountAddresses{}, err
	}
	tapKey := txscript.ComputeTaprootKeyNoScript(wif.PrivKey.PubKey())
	taproot, err := btcutil.NewAddressTaproot(tapKey.SerializeCompressed()[1:33], params)
	if err != nil {
		return model.AccountAddresses{}, err
	}
	return model.AccountAddresses{
		BTCLegacy:  legacy.EncodeAddress(),
		BTCNested:  nested.EncodeAddress(),
		BTCNative:  native.EncodeAddress(),
		BTCTaproot: taproot.EncodeAddress(),
		BTC:        native.EncodeAddress(),
	}, nil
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
