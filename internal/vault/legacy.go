package vault

import (
	"encoding/hex"
	"strings"

	"dogwallet/internal/model"
	ethcrypto "github.com/ethereum/go-ethereum/crypto"
	"github.com/gagliardetto/solana-go"
	"github.com/tyler-smith/go-bip39"
)

func matchesKey(acc model.AccountMeta, chain string, secret []byte) bool {
	switch chain {
	case "ETH":
		hexStr := strings.TrimPrefix(string(secret), "0x")
		privBytes, err := hex.DecodeString(hexStr)
		if err != nil || len(privBytes) != 32 {
			return false
		}
		defer clear(privBytes)
		ecKey, err := ethcrypto.ToECDSA(privBytes)
		if err != nil {
			return false
		}
		return strings.EqualFold(ethcrypto.PubkeyToAddress(ecKey.PublicKey).Hex(), acc.Addresses.ETH)
	case "BTC":
		addrs, err := btcAddressesFromWIF(string(secret))
		if err != nil {
			return false
		}
		want := acc.Addresses.BTCNative
		if want == "" {
			want = acc.Addresses.BTC
		}
		return addrs.BTCNative == want
	case "SOL":
		solKey, err := solana.PrivateKeyFromBase58(string(secret))
		if err != nil {
			return false
		}
		defer clear(solKey)
		return solKey.PublicKey().String() == acc.Addresses.SOL
	}
	return false
}

func matchesPhrase(acc model.AccountMeta, words []byte) bool {
	if acc.Type != model.AccountMnemonic || !bip39.IsMnemonicValid(string(words)) {
		return false
	}
	seed := bip39.NewSeed(string(words), "")
	defer clear(seed)
	eth, _, ethErr := deriveETHFromSeed(seed)
	btcAddrs, _, btcErr := deriveBTCSetFromSeed(seed)
	native := acc.Addresses.BTCNative
	if native == "" {
		native = acc.Addresses.BTC
	}
	return ethErr == nil && btcErr == nil && strings.EqualFold(eth, acc.Addresses.ETH) && btcAddrs.BTCNative == native
}

func validateLegacy(data *model.WalletStoreFile, password string) error {
	if data == nil {
		return errIntegrity
	}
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
			var blob model.EncryptedBlob
			var ok bool
			switch chain {
			case "ETH":
				blob, ok = data.EthKeys[acc.ID]
			case "BTC":
				blob, ok = data.BtcKeys[acc.ID]
			case "SOL":
				blob, ok = data.SolKeys[acc.ID]
			}
			if !ok {
				return errIntegrity
			}
			plain, err := DecryptData(blob, password)
			match := err == nil && matchesKey(acc, chain, plain)
			clear(plain)
			if !match {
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
