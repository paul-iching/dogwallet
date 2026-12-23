package vault

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"

	"dogwallet/internal/model"
)

type integrityAccount struct {
	ID        string                 `json:"id"`
	Type      model.AccountType      `json:"type"`
	Addresses model.AccountAddresses `json:"addresses"`
}

type integrityMaterial struct {
	Version   int                            `json:"version"`
	Accounts  []integrityAccount             `json:"accounts"`
	Mnemonic  *model.EncryptedBlob           `json:"mnemonic,omitempty"`
	Mnemonics map[string]model.EncryptedBlob `json:"mnemonics,omitempty"`
	EthKeys   map[string]model.EncryptedBlob `json:"eth_keys"`
	BtcKeys   map[string]model.EncryptedBlob `json:"btc_keys"`
	SolKeys   map[string]model.EncryptedBlob `json:"sol_keys"`
}

func computeIntegrityDigest(data *model.WalletStoreFile) ([]byte, error) {
	if data == nil {
		return nil, errors.New("空密钥库")
	}
	accounts := make([]integrityAccount, 0, len(data.Accounts))
	for _, a := range data.Accounts {
		accounts = append(accounts, integrityAccount{ID: a.ID, Type: a.Type, Addresses: a.Addresses})
	}
	sort.Slice(accounts, func(i, j int) bool { return accounts[i].ID < accounts[j].ID })
	mat := integrityMaterial{
		Version:   data.Version,
		Accounts:  accounts,
		Mnemonic:  data.Mnemonic,
		Mnemonics: data.Mnemonics,
		EthKeys:   data.EthKeys,
		BtcKeys:   data.BtcKeys,
		SolKeys:   data.SolKeys,
	}
	raw, err := json.Marshal(mat)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	return sum[:], nil
}

func (m *Manager) sealIntegrityLocked(password string) error {
	if m.data == nil || m.data.Version < 2 {
		m.data.Integrity = nil
		return nil
	}
	digest, err := computeIntegrityDigest(m.data)
	if err != nil {
		return err
	}
	blob, err := EncryptData([]byte(hex.EncodeToString(digest)), password)
	if err != nil {
		return err
	}
	m.data.Integrity = &blob
	return nil
}

var errIntegrity = errors.New("密钥库完整性校验失败，已阻止操作。请核对离线备份")

func (m *Manager) verifyIntegrityLocked(password string) error {
	if m.data == nil {
		return nil
	}
	if m.data.Version < 2 {
		return validateLegacy(m.data, password)
	}
	if m.data.Integrity == nil {
		return errors.New("密钥库缺少完整性校验")
	}
	plain, err := DecryptData(*m.data.Integrity, password)
	if err != nil {
		return err
	}
	defer clear(plain)
	digest, err := computeIntegrityDigest(m.data)
	if err != nil {
		return err
	}
	if hex.EncodeToString(digest) != string(plain) {
		return errors.New("密钥库完整性校验失败，文件可能已被篡改")
	}
	return nil
}
