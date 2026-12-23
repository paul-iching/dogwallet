package vault

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/btcsuite/btcd/btcutil"
	"github.com/btcsuite/btcd/btcutil/hdkeychain"
	"github.com/btcsuite/btcd/chaincfg"
	ethcrypto "github.com/ethereum/go-ethereum/crypto"
	"github.com/google/uuid"
	"github.com/tyler-smith/go-bip39"
	"golang.org/x/crypto/pbkdf2"
	"dogwallet/internal/model"
)

var ErrWalletExists = errors.New("本地已存在钱包，拒绝覆盖导入。请先解锁后添加账户")

const pbkdf2Iterations = 100_000

type rateLimitState struct {
	FailedAttempts int   `json:"failed_attempts"`
	LockedUntil    int64 `json:"locked_until"`
}

type Manager struct {
	mu        sync.Mutex
	storePath string
	limitPath string
	data      *model.WalletStoreFile
	limit     rateLimitState
}

func NewManager(dataDir string) (*Manager, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	m := &Manager{
		storePath: filepath.Join(dataDir, "wallet-store.json"),
		limitPath: filepath.Join(dataDir, ".vault-ratelimit.json"),
	}
	if rawLimit, err := os.ReadFile(m.limitPath); err == nil {
		_ = json.Unmarshal(rawLimit, &m.limit)
	}
	rawStore, err := os.ReadFile(m.storePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return m, nil
		}
		return nil, fmt.Errorf("读取密钥库文件失败: %w", err)
	}
	var sf model.WalletStoreFile
	if err := json.Unmarshal(rawStore, &sf); err != nil {
		return nil, fmt.Errorf("解析密钥库文件失败: %w", err)
	}
	m.data = &sf
	return m, nil
}

func (m *Manager) HasWallet() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.data != nil && len(m.data.Accounts) > 0
}

func (m *Manager) GetAccounts() []model.AccountMeta {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.data == nil {
		return nil
	}
	out := make([]model.AccountMeta, len(m.data.Accounts))
	copy(out, m.data.Accounts)
	return out
}

func GenerateMnemonic12() (string, error) {
	entropy, err := bip39.NewEntropy(128)
	if err != nil {
		return "", err
	}
	defer clear(entropy)
	return bip39.NewMnemonic(entropy)
}

func EncryptData(plaintext []byte, password string) (model.EncryptedBlob, error) {
	salt := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return model.EncryptedBlob{}, err
	}
	key := pbkdf2.Key([]byte(password), salt, pbkdf2Iterations, 32, sha512.New)
	defer clear(key)

	block, err := aes.NewCipher(key)
	if err != nil {
		return model.EncryptedBlob{}, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return model.EncryptedBlob{}, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return model.EncryptedBlob{}, err
	}
	ciphertext := gcm.Seal(nil, nonce, plaintext, nil)

	return model.EncryptedBlob{
		SaltHex:       hex.EncodeToString(salt),
		NonceHex:      hex.EncodeToString(nonce),
		CiphertextHex: hex.EncodeToString(ciphertext),
		Iterations:    pbkdf2Iterations,
	}, nil
}

func DecryptData(blob model.EncryptedBlob, password string) ([]byte, error) {
	salt, err := hex.DecodeString(blob.SaltHex)
	if err != nil {
		return nil, err
	}
	nonce, err := hex.DecodeString(blob.NonceHex)
	if err != nil {
		return nil, err
	}
	ciphertext, err := hex.DecodeString(blob.CiphertextHex)
	if err != nil {
		return nil, err
	}
	iters := blob.Iterations
	if iters <= 0 {
		iters = pbkdf2Iterations
	}
	key := pbkdf2.Key([]byte(password), salt, iters, 32, sha512.New)
	defer clear(key)

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	plain, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return nil, errors.New("解锁密码错误或密文已损坏")
	}
	return plain, nil
}

func (m *Manager) VerifyPassword(password string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.checkAndVerifyPasswordLocked(password)
}

func (m *Manager) checkAndVerifyPasswordLocked(password string) error {
	if m.data == nil {
		return errors.New("尚未初始化钱包")
	}
	now := time.Now().Unix()
	if m.limit.LockedUntil > now {
		return fmt.Errorf("密码连续错误次数过多，请 %d 秒后重试", m.limit.LockedUntil-now)
	}

	plain, err := DecryptData(m.data.PasswordVerify, password)
	if err != nil {
		m.limit.FailedAttempts++
		if m.limit.FailedAttempts >= 5 {
			m.limit.LockedUntil = now + 60
		}
		m.saveRateLimitLocked()
		if m.limit.LockedUntil > now {
			return fmt.Errorf("密码错误已达 5 次上限，请 60 秒后重试")
		}
		return fmt.Errorf("解锁密码错误（剩余尝试次数: %d）", 5-m.limit.FailedAttempts)
	}
	clear(plain)

	if m.limit.FailedAttempts > 0 || m.limit.LockedUntil > 0 {
		m.limit.FailedAttempts = 0
		m.limit.LockedUntil = 0
		m.saveRateLimitLocked()
	}
	return nil
}

func (m *Manager) saveRateLimitLocked() {
	if raw, err := json.Marshal(m.limit); err == nil {
		_ = os.WriteFile(m.limitPath, raw, 0o600)
	}
}

func (m *Manager) CreateFromMnemonic(mnemonic string, password string) (model.AccountMeta, error) {
	mnemonic = strings.TrimSpace(mnemonic)
	if !bip39.IsMnemonicValid(mnemonic) {
		return model.AccountMeta{}, errors.New("无效的 BIP-39 助记词")
	}
	if len(password) < 8 {
		return model.AccountMeta{}, errors.New("解锁密码长度不能少于 8 位")
	}

	m.mu.Lock()
	exists := m.data != nil && len(m.data.Accounts) > 0
	m.mu.Unlock()
	if exists {
		return model.AccountMeta{}, ErrWalletExists
	}

	seed := bip39.NewSeed(mnemonic, "")
	defer clear(seed)

	// 1. ETH BIP-44 m/44'/60'/0'/0/0
	ethAddr, ethPrivHex, err := deriveETHFromSeed(seed)
	if err != nil {
		return model.AccountMeta{}, err
	}

	// 2. BTC BIP-84 m/84'/0'/0'/0/0
	btcAddr, btcWIF, err := deriveBTCFromSeed(seed)
	if err != nil {
		return model.AccountMeta{}, err
	}

	// 3. SOL SLIP-0010 m/44'/501'/0'/0'
	solAddr, solPrivB58, err := deriveSOLFromSeed(seed)
	if err != nil {
		return model.AccountMeta{}, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.data != nil && len(m.data.Accounts) > 0 {
		return model.AccountMeta{}, ErrWalletExists
	}

	verifyBlob, err := EncryptData([]byte("OK"), password)
	if err != nil {
		return model.AccountMeta{}, err
	}
	mnemBlob, err := EncryptData([]byte(mnemonic), password)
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

	accID := uuid.NewString()
	meta := model.AccountMeta{
		ID:   accID,
		Name: "Main Wallet",
		Type: model.AccountMnemonic,
		Addresses: model.AccountAddresses{
			ETH: ethAddr,
			BTC: btcAddr,
			SOL: solAddr,
		},
	}

	m.data = &model.WalletStoreFile{
		Version:        1,
		PasswordVerify: verifyBlob,
		Mnemonic:       &mnemBlob,
		Accounts:       []model.AccountMeta{meta},
		EthKeys:        map[string]model.EncryptedBlob{accID: ethBlob},
		BtcKeys:        map[string]model.EncryptedBlob{accID: btcBlob},
		SolKeys:        map[string]model.EncryptedBlob{accID: solBlob},
	}

	return meta, m.saveAtomicLocked()
}

func (m *Manager) ImportWatchWallet(name string, addrs model.AccountAddresses) (model.AccountMeta, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.data == nil {
		return model.AccountMeta{}, errors.New("请先创建或导入至少一个主钱包后再添加观察钱包")
	}
	if strings.TrimSpace(name) == "" {
		name = fmt.Sprintf("Watch #%d", len(m.data.Accounts)+1)
	}
	meta := model.AccountMeta{
		ID:        uuid.NewString(),
		Name:      name,
		Type:      model.AccountWatchOnly,
		Addresses: addrs,
	}
	m.data.Accounts = append(m.data.Accounts, meta)
	return meta, m.saveAtomicLocked()
}

func (m *Manager) WithDecryptedSecret(accountID, chain, password string, fn func(secret []byte) error) error {
	m.mu.Lock()
	if err := m.checkAndVerifyPasswordLocked(password); err != nil {
		m.mu.Unlock()
		return err
	}

	var blob model.EncryptedBlob
	var ok bool
	switch strings.ToUpper(chain) {
	case "ETH":
		blob, ok = m.data.EthKeys[accountID]
	case "BTC":
		blob, ok = m.data.BtcKeys[accountID]
	case "SOL":
		blob, ok = m.data.SolKeys[accountID]
	}
	m.mu.Unlock()

	if !ok {
		return errors.New("未找到该账户对应的私钥（可能为观察钱包）")
	}

	secret, err := DecryptData(blob, password)
	if err != nil {
		return err
	}
	defer clear(secret)
	return fn(secret)
}

func (m *Manager) saveAtomicLocked() error {
	raw, err := json.MarshalIndent(m.data, "", "  ")
	if err != nil {
		return err
	}
	tmpPath := m.storePath + ".tmp"
	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(raw); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmpPath, m.storePath)
}

func deriveETHFromSeed(seed []byte) (string, string, error) {
	master, err := hdkeychain.NewMaster(seed, &chaincfg.MainNetParams)
	if err != nil {
		return "", "", err
	}
	path := []uint32{hdkeychain.HardenedKeyStart + 44, hdkeychain.HardenedKeyStart + 60, hdkeychain.HardenedKeyStart + 0, 0, 0}
	key := master
	for _, idx := range path {
		key, err = key.Derive(idx)
		if err != nil {
			return "", "", err
		}
	}
	ecPriv, err := key.ECPrivKey()
	if err != nil {
		return "", "", err
	}
	privBytes := ecPriv.Serialize()
	defer clear(privBytes)

	ecdsaKey, err := ethcrypto.ToECDSA(privBytes)
	if err != nil {
		return "", "", err
	}
	return ethcrypto.PubkeyToAddress(ecdsaKey.PublicKey).Hex(), hex.EncodeToString(privBytes), nil
}

func deriveBTCFromSeed(seed []byte) (string, string, error) {
	master, err := hdkeychain.NewMaster(seed, &chaincfg.MainNetParams)
	if err != nil {
		return "", "", err
	}
	path := []uint32{hdkeychain.HardenedKeyStart + 84, hdkeychain.HardenedKeyStart + 0, hdkeychain.HardenedKeyStart + 0, 0, 0}
	key := master
	for _, idx := range path {
		key, err = key.Derive(idx)
		if err != nil {
			return "", "", err
		}
	}
	ecPriv, err := key.ECPrivKey()
	if err != nil {
		return "", "", err
	}
	wif, err := btcutil.NewWIF(ecPriv, &chaincfg.MainNetParams, true)
	if err != nil {
		return "", "", err
	}
	pubHash := btcutil.Hash160(wif.SerializePubKey())
	addr, err := btcutil.NewAddressWitnessPubKeyHash(pubHash, &chaincfg.MainNetParams)
	if err != nil {
		return "", "", err
	}
	return addr.EncodeAddress(), wif.String(), nil
}

