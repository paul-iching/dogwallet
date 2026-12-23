package model

type AccountType string

const (
	AccountMnemonic   AccountType = "mnemonic"
	AccountPrivateKey AccountType = "private_key"
	AccountWatchOnly  AccountType = "watch"
)

type BTCAddressType string

const (
	BTCNative  BTCAddressType = "p2wpkh"
	BTCLegacy  BTCAddressType = "legacy"
	BTCNested  BTCAddressType = "nested"
	BTCTaproot BTCAddressType = "taproot"
)

type AccountAddresses struct {
	ETH        string `json:"eth,omitempty"`
	BTC        string `json:"btc,omitempty"`
	BTCLegacy  string `json:"btc_legacy,omitempty"`
	BTCNested  string `json:"btc_nested,omitempty"`
	BTCNative  string `json:"btc_native,omitempty"`
	BTCTaproot string `json:"btc_taproot,omitempty"`
	SOL        string `json:"sol,omitempty"`
}

func (a AccountAddresses) BTCForType(t BTCAddressType) string {
	switch t {
	case BTCLegacy:
		if a.BTCLegacy != "" {
			return a.BTCLegacy
		}
	case BTCNested:
		if a.BTCNested != "" {
			return a.BTCNested
		}
	case BTCTaproot:
		if a.BTCTaproot != "" {
			return a.BTCTaproot
		}
	default:
		if a.BTCNative != "" {
			return a.BTCNative
		}
	}
	return a.BTC
}

type AccountMeta struct {
	ID                    string           `json:"id"`
	Name                  string           `json:"name"`
	Type                  AccountType      `json:"type"`
	Addresses             AccountAddresses `json:"addresses"`
	DefaultBTCAddressType BTCAddressType   `json:"default_btc_address_type,omitempty"`
}

func (a AccountMeta) ActiveBTCAddress() string {
	t := a.DefaultBTCAddressType
	if t == "" {
		t = BTCNative
	}
	return a.Addresses.BTCForType(t)
}

type EncryptedBlob struct {
	KDF           string `json:"kdf,omitempty"`
	SaltHex       string `json:"salt_hex"`
	NonceHex      string `json:"nonce_hex"`
	CiphertextHex string `json:"ciphertext_hex"`
	Iterations    int    `json:"iterations,omitempty"`
	MemoryKiB     uint32 `json:"memory_kib,omitempty"`
	TimeCost      uint32 `json:"time_cost,omitempty"`
	Parallelism   uint8  `json:"parallelism,omitempty"`
}

const (
	KDFPBKDF2   = "pbkdf2"
	KDFArgon2id = "argon2id"
)

type WalletStoreFile struct {
	Version        int                      `json:"version"`
	PasswordVerify EncryptedBlob            `json:"password_verify"`
	Integrity      *EncryptedBlob           `json:"integrity,omitempty"`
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
