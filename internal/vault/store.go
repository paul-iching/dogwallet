package vault

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"dogwallet/internal/model"
	"github.com/btcsuite/btcd/btcutil/hdkeychain"
	"github.com/btcsuite/btcd/chaincfg"
	ethcrypto "github.com/ethereum/go-ethereum/crypto"
	"github.com/gofrs/flock"
	"github.com/google/uuid"
	"github.com/tyler-smith/go-bip39"
)

var (
	ErrWalletExists                = errors.New("本地已存在钱包，拒绝覆盖导入。请先解锁后添加账户")
	ErrUpgradeRequired             = errors.New("请先在安全中心修改密码升级密钥库后再添加账户")
	ErrUpgradeConfirmationRequired = errors.New("导入第二套助记词将升级到 v3，请确认已离线备份后重试")
	ErrWatchOnlyNoSecret           = errors.New("观察账户不能解密或导出私钥")
)

type rateLimitState struct {
	FailedAttempts int   `json:"failed_attempts"`
	LockedUntil    int64 `json:"locked_until"`
}

type Manager struct {
	mu         sync.Mutex
	storePath  string
	limitPath  string
	data       *model.WalletStoreFile
	limit      rateLimitState
	fileLock   *flock.Flock
	fileDigest string
}

func NewManager(dataDir string) (*Manager, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	m := &Manager{
		storePath: filepath.Join(dataDir, "wallet-store.json"),
		limitPath: filepath.Join(dataDir, ".vault-ratelimit.json"),
	}
	if err := rejectSymlink(m.storePath); err != nil {
		return nil, err
	}
	if rawLimit, err := os.ReadFile(m.limitPath); err == nil {
		_ = json.Unmarshal(rawLimit, &m.limit)
	}
	digest, err := fileSHA256(m.storePath)
	if err != nil {
		return nil, fmt.Errorf("读取密钥库文件失败: %w", err)
	}
	m.fileDigest = digest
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
	if sf.EthKeys == nil {
		sf.EthKeys = map[string]model.EncryptedBlob{}
	}
	if sf.BtcKeys == nil {
		sf.BtcKeys = map[string]model.EncryptedBlob{}
	}
	if sf.SolKeys == nil {
		sf.SolKeys = map[string]model.EncryptedBlob{}
	}
	m.data = &sf
	return m, nil
}

func (m *Manager) HasWallet() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.data != nil && len(m.data.Accounts) > 0
}

func (m *Manager) Version() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.data == nil {
		return 0
	}
	return m.data.Version
}

func (m *Manager) NeedsPasswordUpgrade() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.data != nil && m.data.Version < 2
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

	if err := m.verifyIntegrityLocked(password); err != nil {
		return err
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
		_ = os.WriteFile(m.limitPath, raw, 0o600)
	}
}

func (m *Manager) CreateFromMnemonic(mnemonic string, password string) (model.AccountMeta, error) {
	mnemonic = strings.TrimSpace(mnemonic)
	if !bip39.IsMnemonicValid(mnemonic) {
		return model.AccountMeta{}, errors.New("无效的 BIP-39 助记词")
	}
	if err := validateNewPassword(password); err != nil {
		return model.AccountMeta{}, err
	}

	m.mu.Lock()
	exists := m.data != nil && len(m.data.Accounts) > 0
	m.mu.Unlock()
	if exists {
		return model.AccountMeta{}, ErrWalletExists
	}

	meta, store, err := buildMnemonicAccount("Main Wallet", mnemonic, password)
	if err != nil {
		return model.AccountMeta{}, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.data != nil && len(m.data.Accounts) > 0 {
		return model.AccountMeta{}, ErrWalletExists
	}
	m.data = store
	if err := m.sealIntegrityLocked(password); err != nil {
		m.data = nil
		return model.AccountMeta{}, err
	}
	return meta, m.saveAtomicLocked()
}

func buildMnemonicAccount(name, mnemonic, password string) (model.AccountMeta, *model.WalletStoreFile, error) {
	seed := bip39.NewSeed(mnemonic, "")
	defer clear(seed)

	ethAddr, ethPrivHex, err := deriveETHFromSeed(seed)
	if err != nil {
		return model.AccountMeta{}, nil, err
	}
	btcAddrs, btcWIF, err := deriveBTCSetFromSeed(seed)
	if err != nil {
		return model.AccountMeta{}, nil, err
	}
	solAddr, solPrivB58, err := deriveSOLFromSeed(seed)
	if err != nil {
		return model.AccountMeta{}, nil, err
	}

	verifyBlob, err := EncryptData([]byte("OK"), password)
	if err != nil {
		return model.AccountMeta{}, nil, err
	}
	mnemBlob, err := EncryptData([]byte(mnemonic), password)
	if err != nil {
		return model.AccountMeta{}, nil, err
	}
	ethBlob, err := EncryptData([]byte(ethPrivHex), password)
	if err != nil {
		return model.AccountMeta{}, nil, err
	}
	btcBlob, err := EncryptData([]byte(btcWIF), password)
	if err != nil {
		return model.AccountMeta{}, nil, err
	}
	solBlob, err := EncryptData([]byte(solPrivB58), password)
	if err != nil {
		return model.AccountMeta{}, nil, err
	}

	accID := uuid.NewString()
	if strings.TrimSpace(name) == "" {
		name = "Main Wallet"
	}
	btcAddrs.ETH = ethAddr
	btcAddrs.SOL = solAddr
	meta := model.AccountMeta{
		ID:                    accID,
		Name:                  name,
		Type:                  model.AccountMnemonic,
		Addresses:             btcAddrs,
		DefaultBTCAddressType: model.BTCNative,
	}
	store := &model.WalletStoreFile{
		Version:        2,
		PasswordVerify: verifyBlob,
		Mnemonic:       &mnemBlob,
		Accounts:       []model.AccountMeta{meta},
		EthKeys:        map[string]model.EncryptedBlob{accID: ethBlob},
		BtcKeys:        map[string]model.EncryptedBlob{accID: btcBlob},
		SolKeys:        map[string]model.EncryptedBlob{accID: solBlob},
	}
	return meta, store, nil
}

func (m *Manager) requireWritableVersionLocked() error {
	if m.data == nil {
		return errors.New("尚未初始化钱包")
	}
	if m.data.Version < 2 {
		return ErrUpgradeRequired
	}
	return nil
}

func (m *Manager) ImportWatchWallet(name string, addrs model.AccountAddresses) (model.AccountMeta, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.requireWritableVersionLocked(); err != nil {
		if m.data == nil {
			return model.AccountMeta{}, errors.New("请先创建或导入至少一个主钱包后再添加观察钱包")
		}
		return model.AccountMeta{}, err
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
	if acc, ok := m.accountByIDLocked(accountID); ok && acc.Type == model.AccountWatchOnly {
		m.mu.Unlock()
		return ErrWatchOnlyNoSecret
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

func (m *Manager) accountByIDLocked(id string) (model.AccountMeta, bool) {
	if m.data == nil {
		return model.AccountMeta{}, false
	}
	for _, a := range m.data.Accounts {
		if a.ID == id {
			return a, true
		}
	}
	return model.AccountMeta{}, false
}

func (m *Manager) saveAtomicLocked() error {
	if err := rejectSymlink(m.storePath); err != nil {
		return err
	}
	if err := m.lockStore(); err != nil {
		return err
	}
	defer func() { _ = m.fileLock.Unlock() }()

	current, err := fileSHA256(m.storePath)
	if err != nil {
		return err
	}
	if m.fileDigest != "" && current != "" && current != m.fileDigest {
		return errors.New("密钥库文件在写入前已被其他进程修改")
	}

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
	if err := os.Rename(tmpPath, m.storePath); err != nil {
		return err
	}
	digest, err := fileSHA256(m.storePath)
	if err != nil {
		return err
	}
	m.fileDigest = digest
	return nil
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
