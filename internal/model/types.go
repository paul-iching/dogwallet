package model

import "dogwallet/internal/bitcoin"

type AccountType string

const (
	AccountMnemonic   AccountType = "mnemonic"
	AccountPrivateKey AccountType = "private_key"
	AccountWatchOnly  AccountType = "watch"
)

type AccountAddresses struct {
	ETH string `json:"eth,omitempty"`
	BTC string `json:"btc,omitempty"`
	SOL string `json:"sol,omitempty"`
}

type AccountMeta struct {
	Bitcoin   bitcoin.Addresses `json:"-"`
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	Type      AccountType       `json:"type"`
	Addresses AccountAddresses  `json:"addresses"`
}

type EncryptedBlob struct {
	KDF           string `json:"kdf,omitempty"`
	SaltHex       string `json:"salt_hex"`
	NonceHex      string `json:"nonce_hex"`
	CiphertextHex string `json:"ciphertext_hex"`
	Iterations    int    `json:"iterations"`
}

type WalletStoreFile struct {
	Version        int                      `json:"version"`
	PasswordVerify EncryptedBlob            `json:"password_verify"`
	Mnemonic       *EncryptedBlob           `json:"mnemonic,omitempty"`
	Mnemonics      map[string]EncryptedBlob `json:"mnemonics,omitempty"`
	Accounts       []AccountMeta            `json:"accounts"`
	EthKeys        map[string]EncryptedBlob `json:"eth_keys"`
	BtcKeys        map[string]EncryptedBlob `json:"btc_keys"`
	SolKeys        map[string]EncryptedBlob `json:"sol_keys"`
}

type ChainConfig struct {
	ChainID      uint64   `json:"chain_id"`
	Name         string   `json:"name"`
	RPCURLs      []string `json:"rpc_urls"`
	NativeSymbol string   `json:"native_symbol"`
	Decimals     uint8    `json:"decimals"`
	ExplorerURL  string   `json:"explorer_url"`
	IsEIP1559    bool     `json:"is_eip1559"`
	IsOPStack    bool     `json:"is_op_stack"`
	IsBuiltin    bool     `json:"is_builtin"`
	IsEnabled    bool     `json:"is_enabled"`
}
