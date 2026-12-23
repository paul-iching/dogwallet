package vault

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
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
	"github.com/gagliardetto/solana-go"
	"github.com/google/uuid"
	"github.com/tyler-smith/go-bip39"
	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/pbkdf2"

	"dogwallet/internal/bitcoin"
	"dogwallet/internal/chains"
	"dogwallet/internal/model"
)

const pbkdf2Iterations = 100_000 // legacy v1
const argonProfile = "argon2id-v19-m65536-t3-p4"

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
	revision  [32]byte
}

func NewManager(dataDir string) (*Manager, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	m := &Manager{
		storePath: filepath.Join(dataDir, "wallet-store.json"),
		limitPath: filepath.Join(dataDir, ".vault-ratelimit.json"),
	}
	if rawLimit, err := readStore(m.limitPath); err == nil {
		_ = json.Unmarshal(rawLimit, &m.limit)
	}
	if rawStore, err := readStore(m.storePath); err == nil {
		m.revision = sha256.Sum256(rawStore)
		var sf model.WalletStoreFile
		if err := json.Unmarshal(rawStore, &sf); err != nil {
			return nil, fmt.Errorf("解析密钥库文件失败: %w", err)
		}
		if (sf.Version != 1 && sf.Version != 2 && sf.Version != multiPhraseVersion) || len(sf.Accounts) == 0 || !validPhraseLayout(&sf) {
			return nil, errors.New("密钥库版本或账户信息无效")
		}
		m.data = &sf
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("读取密钥库失败: %w", err)
	}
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
	key := deriveKey(password, salt, true)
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
		KDF:           argonProfile,
	}, nil
}

func DecryptData(blob model.EncryptedBlob, password string) ([]byte, error) {
	modern := blob.KDF == argonProfile && blob.Iterations == 0
	legacy := blob.KDF == "" && (blob.Iterations == pbkdf2Iterations || blob.Iterations == 0)
	if (!modern && !legacy) || len(blob.SaltHex) != 32 || len(blob.NonceHex) != 24 || len(blob.CiphertextHex) < 32 || len(blob.CiphertextHex) > 8192 {
		return nil, errors.New("密钥库参数或密文长度无效")
	}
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
	key := deriveKey(password, salt, modern)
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
	if err := m.checkAndVerifyPasswordLocked(password); err != nil {
		return err
	}
	return m.populateBitcoinLocked(password)
}

func (m *Manager) checkAndVerifyPasswordLocked(password string) error {
	if m.data == nil {
		return errors.New("尚未初始化钱包")
	}
	raw, err := readStore(m.storePath)
	if err != nil || sha256.Sum256(raw) != m.revision {
		return errors.New("密钥库文件已变更或无法读取，请重新打开钱包核对")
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
	defer clear(plain)
	if m.data.Version == 1 {
		if m.data.PasswordVerify.KDF != "" || !bytes.Equal(plain, []byte("OK")) {
			return errIntegrity
		}
		if err := validateLegacy(m.data, password); err != nil {
			return err
		}
	} else if m.data.PasswordVerify.KDF != argonProfile || !bytes.Equal(plain, manifest(m.data)) {
		return errIntegrity
	}
	if m.limit.FailedAttempts > 0 || m.limit.LockedUntil > 0 {
		m.limit.FailedAttempts = 0
		m.limit.LockedUntil = 0
		m.saveRateLimitLocked()
	}
	return nil
}

func (m *Manager) saveRateLimitLocked() {
	if raw, err := json.Marshal(m.limit); err == nil {
		_ = writePrivate(m.limitPath, raw)
	}
}

func (m *Manager) CreateFromMnemonic(mnemonic string, password string) (model.AccountMeta, error) {
	return m.storeMnemonic("Main Wallet", mnemonic, password, true)
}

func (m *Manager) ImportMnemonic(name, mnemonic, password string) (model.AccountMeta, error) {
	return m.storeMnemonic(name, mnemonic, password, false)
}

func (m *Manager) storeMnemonic(name, mnemonic, password string, create bool) (model.AccountMeta, error) {
	mnemonic = strings.Join(strings.Fields(mnemonic), " ")
	if !bip39.IsMnemonicValid(mnemonic) {
		return model.AccountMeta{}, errors.New("无效的 BIP-39 助记词")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if create && m.data != nil {
		return model.AccountMeta{}, errors.New("已有密钥库，请从添加账户导入助记词")
	}
	if !create && m.data == nil {
		return model.AccountMeta{}, errors.New("请先创建钱包")
	}
	next, err := m.nextStoreLocked(password)
	if err != nil {
		return model.AccountMeta{}, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = fmt.Sprintf("HD Wallet #%d", len(next.Accounts)+1)
	}

	seed := bip39.NewSeed(mnemonic, "")
	defer clear(seed)

	// 1. ETH BIP-44 m/44'/60'/0'/0/0
	ethAddr, ethPrivHex, err := deriveETHFromSeed(seed)
	if err != nil {
		return model.AccountMeta{}, err
	}

	// 2. BTC: derive the four public addresses and the original BIP84 key once.
	addresses, btcWIF, err := deriveBitcoinAddresses(seed, true)
	if err != nil {
		return model.AccountMeta{}, err
	}

	// 3. SOL SLIP-0010 m/44'/501'/0'/0'
	solAddr, solPrivB58, err := deriveSOLFromSeed(seed)
	if err != nil {
		return model.AccountMeta{}, err
	}

	addrs := model.AccountAddresses{ETH: ethAddr, BTC: addresses[bitcoin.Native], SOL: solAddr}
	if err := validateNewAccount(next.Accounts, name, addrs, model.AccountMnemonic); err != nil {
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
		Bitcoin:   addresses,
		ID:        accID,
		Name:      name,
		Type:      model.AccountMnemonic,
		Addresses: addrs,
	}
	addPhrase(next, accID, mnemBlob)
	next.Accounts = append(next.Accounts, meta)
	next.EthKeys[accID], next.BtcKeys[accID], next.SolKeys[accID] = ethBlob, btcBlob, solBlob
	if err := m.commitStoreLocked(next, password); err != nil {
		return model.AccountMeta{}, err
	}
	return meta, nil
}

func (m *Manager) ImportWatchWallet(name string, addrs model.AccountAddresses, password string) (model.AccountMeta, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.data == nil {
		return model.AccountMeta{}, errors.New("请先创建或导入至少一个主钱包后再添加观察钱包")
	}
	next, err := m.nextStoreLocked(password)
	if err != nil {
		return model.AccountMeta{}, err
	}
	count := 0
	for k, addr := range map[string]string{"ETH": addrs.ETH, "BTC": addrs.BTC, "SOL": addrs.SOL} {
		if addr == "" {
			continue
		}
		result, err := chains.ValidateAndNormalizeAddress(k, addr, nil)
		if err != nil {
			return model.AccountMeta{}, err
		}
		switch k {
		case "ETH":
			addrs.ETH = result.Normalized
		case "SOL":
			addrs.SOL = result.Normalized
		case "BTC":
			addrs.BTC = result.Normalized
		}
		count++
	}
	if count != 1 {
		return model.AccountMeta{}, errors.New("请选择一个有效的观察地址")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = fmt.Sprintf("Watch #%d", len(m.data.Accounts)+1)
	}
	if err := validateNewAccount(m.data.Accounts, name, addrs, model.AccountWatchOnly); err != nil {
		return model.AccountMeta{}, err
	}
	meta := model.AccountMeta{
		ID:        uuid.NewString(),
		Name:      name,
		Type:      model.AccountWatchOnly,
		Addresses: addrs,
	}
	next.Accounts = append(next.Accounts, meta)
	if err := m.commitStoreLocked(next, password); err != nil {
		return model.AccountMeta{}, err
	}
	return meta, nil
}

func (m *Manager) WithDecryptedSecret(accountID, chain, password string, fn func(secret []byte) error) error {
	m.mu.Lock()
	if err := m.checkAndVerifyPasswordLocked(password); err != nil {
		m.mu.Unlock()
		return err
	}

	var account model.AccountMeta
	for _, acc := range m.data.Accounts {
		if acc.ID == accountID {
			account = acc
			break
		}
	}
	if account.ID == "" || account.Type == model.AccountWatchOnly {
		m.mu.Unlock()
		return errIntegrity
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
	if !matchesKey(account, strings.ToUpper(chain), secret) {
		return errIntegrity
	}
	return fn(secret)
}

func deriveKey(password string, salt []byte, modern bool) []byte {
	pwd := []byte(password)
	defer clear(pwd)
	if modern {
		return argon2.IDKey(pwd, salt, 3, 64*1024, 4, 32)
	}
	return pbkdf2.Key(pwd, salt, pbkdf2Iterations, 32, sha512.New)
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
	return deriveBitcoin(seed, bitcoin.Native, true)
}

func deriveBitcoin(seed []byte, f bitcoin.Format, export bool) (string, string, error) {
	master, err := hdkeychain.NewMaster(seed, &chaincfg.MainNetParams)
	if err != nil {
		return "", "", err
	}
	defer master.Zero()
	return deriveBitcoinBranch(master, f, export)
}

func deriveBitcoinBranch(master *hdkeychain.ExtendedKey, f bitcoin.Format, export bool) (string, string, error) {
	if !f.Valid() {
		return "", "", errors.New("未知 Bitcoin 地址格式")
	}
	var err error
	path := []uint32{hdkeychain.HardenedKeyStart + f.Purpose(), hdkeychain.HardenedKeyStart + 0, hdkeychain.HardenedKeyStart + 0, 0, 0}
	key := master
	for _, idx := range path {
		key, err = key.Derive(idx)
		if err != nil {
			return "", "", err
		}
		defer key.Zero()
	}
	ecPriv, err := key.ECPrivKey()
	if err != nil {
		return "", "", err
	}
	defer ecPriv.Zero()
	wif, err := btcutil.NewWIF(ecPriv, &chaincfg.MainNetParams, true)
	if err != nil {
		return "", "", err
	}
	addr, err := bitcoin.Address(wif, f)
	if err != nil {
		return "", "", err
	}
	if !export {
		return addr.EncodeAddress(), "", nil
	}
	return addr.EncodeAddress(), wif.String(), nil
}

func deriveSOLFromSeed(seed []byte) (string, string, error) {
	priv := solana.PrivateKey(deriveSolanaPrivateKey(seed))
	defer clear(priv)
	return priv.PublicKey().String(), priv.String(), nil
}
