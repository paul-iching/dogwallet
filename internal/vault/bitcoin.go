package vault

import (
	"strings"

	"dogwallet/internal/bitcoin"
	"dogwallet/internal/model"

	"github.com/btcsuite/btcd/btcutil"
	"github.com/btcsuite/btcd/btcutil/hdkeychain"
	"github.com/btcsuite/btcd/chaincfg"
	"github.com/tyler-smith/go-bip39"
)

func seedAddresses(seed []byte) (bitcoin.Addresses, error) {
	addresses, _, err := deriveBitcoinAddresses(seed, false)
	return addresses, err
}

// Reuse the BIP32 master across the four independent hardened branches.
// Only produce a WIF string when the native key needs to be stored.
func deriveBitcoinAddresses(seed []byte, exportNative bool) (bitcoin.Addresses, string, error) {
	master, err := hdkeychain.NewMaster(seed, &chaincfg.MainNetParams)
	if err != nil {
		return bitcoin.Addresses{}, "", err
	}
	defer master.Zero()
	var out bitcoin.Addresses
	var native string
	for i := range out {
		f := bitcoin.Format(i)
		addr, wif, err := deriveBitcoinBranch(master, f, exportNative && f == bitcoin.Native)
		if err != nil {
			return bitcoin.Addresses{}, "", err
		}
		out[i] = addr
		if f == bitcoin.Native {
			native = wif
		}
	}
	return out, native, nil
}

func keyAddresses(secret string) (bitcoin.Addresses, error) {
	var out bitcoin.Addresses
	key, err := btcutil.DecodeWIF(secret)
	if err != nil {
		return out, err
	}
	defer key.PrivKey.Zero()
	for i := range out {
		a, err := bitcoin.Address(key, bitcoin.Format(i))
		if err != nil {
			return bitcoin.Addresses{}, err
		}
		out[i] = a.EncodeAddress()
	}
	return out, nil
}

// The authenticated BIP84 address stays on disk. Rebuild public alternatives
// only after authentication, without changing existing vaults or their manifests.
func (m *Manager) populateBitcoinLocked(password string) error {
	for i := range m.data.Accounts {
		a := &m.data.Accounts[i]
		if a.Addresses.BTC == "" || a.Type == model.AccountWatchOnly || a.Bitcoin[bitcoin.Native] != "" {
			continue
		}
		blob, ok := m.data.BtcKeys[a.ID]
		if a.Type == model.AccountMnemonic {
			blob, ok = m.phraseLocked(*a)
		}
		if !ok {
			return errIntegrity
		}
		plain, err := DecryptData(blob, password)
		if err != nil {
			return err
		}
		var addresses bitcoin.Addresses
		if a.Type == model.AccountMnemonic {
			seed := bip39.NewSeed(string(plain), "")
			addresses, err = seedAddresses(seed)
			clear(seed)
		} else {
			addresses, err = keyAddresses(string(plain))
		}
		clear(plain)
		if err != nil || addresses[bitcoin.Native] != a.Addresses.BTC {
			return errIntegrity
		}
		a.Bitcoin = addresses
	}
	return nil
}

// WithAddressSecret binds signing/export to a specific address of this account.
// Never use a UI-supplied path or pass a BIP84 WIF to a different HD branch.
func (m *Manager) WithAddressSecret(id, chain, password, address string, fn func([]byte) error) error {
	if !strings.EqualFold(chain, "BTC") {
		return m.WithDecryptedSecret(id, chain, password, fn)
	}
	m.mu.Lock()
	key, err := m.bitcoinSecretLocked(id, password, address)
	m.mu.Unlock()
	if err != nil {
		return err
	}
	defer clear(key)
	return fn(key)
}

func (m *Manager) bitcoinSecretLocked(id, password, address string) ([]byte, error) {
	if err := m.checkAndVerifyPasswordLocked(password); err != nil {
		return nil, err
	}
	if err := m.populateBitcoinLocked(password); err != nil {
		return nil, err
	}
	for _, a := range m.data.Accounts {
		if a.ID != id || a.Type == model.AccountWatchOnly {
			continue
		}
		f, ok := a.Bitcoin.Find(address)
		if !ok {
			return nil, errIntegrity
		}
		if a.Type == model.AccountMnemonic && f != bitcoin.Native {
			blob, ok := m.phraseLocked(a)
			if !ok {
				return nil, errIntegrity
			}
			words, err := DecryptData(blob, password)
			if err != nil {
				return nil, err
			}
			seed := bip39.NewSeed(string(words), "")
			clear(words)
			defer clear(seed)
			addr, wif, err := deriveBitcoin(seed, f, true)
			if err != nil || addr != address {
				return nil, errIntegrity
			}
			return []byte(wif), nil
		}
		key, err := DecryptData(m.data.BtcKeys[id], password)
		if err != nil {
			return nil, err
		}
		if !matchesBitcoinKey(key, f, address, a.Addresses.BTC) {
			clear(key)
			return nil, errIntegrity
		}
		return key, nil
	}
	return nil, errIntegrity
}

// Check only the selected script and the authenticated native address.
// Avoid deriving all four scripts when authorizing one transaction.
func matchesBitcoinKey(secret []byte, f bitcoin.Format, address, native string) bool {
	key, err := btcutil.DecodeWIF(string(secret))
	if err != nil {
		return false
	}
	defer key.PrivKey.Zero()
	a, err := bitcoin.Address(key, bitcoin.Native)
	if err != nil || a.EncodeAddress() != native {
		return false
	}
	if f == bitcoin.Native {
		return address == native
	}
	a, err = bitcoin.Address(key, f)
	return err == nil && a.EncodeAddress() == address
}
