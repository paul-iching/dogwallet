package infra

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"dogwallet/internal/model"

	_ "modernc.org/sqlite"
)

type TransactionRecord struct {
	Hash           string `json:"hash"`
	AccountID      string `json:"account_id"`
	Chain          string `json:"chain"`
	ChainID        uint64 `json:"chain_id"`
	Direction      string `json:"direction"`
	FromAddress    string `json:"from_address"`
	ToAddress      string `json:"to_address"`
	AmountDisplay  string `json:"amount_display"`
	FeeDisplay     string `json:"fee_display"`
	Status         string `json:"status"`
	Nonce          uint64 `json:"nonce"`
	RawTxHex       string `json:"raw_tx_hex,omitempty"`
	PrevInputsJSON string `json:"prev_inputs_json,omitempty"`
	FirstInput     string `json:"first_input,omitempty"`
	CanRBF         bool   `json:"can_rbf"`
	CreatedAt      int64  `json:"created_at"`
	UpdatedAt      int64  `json:"updated_at"`
}

type CustomTokenRecord struct {
	ID              string `json:"id"`
	Chain           string `json:"chain"`
	ChainID         uint64 `json:"chain_id"`
	ContractAddress string `json:"contract_address"`
	Symbol          string `json:"symbol"`
	Name            string `json:"name"`
	Decimals        uint8  `json:"decimals"`
	IsToken2022     bool   `json:"is_token_2022"`
	AddedAt         int64  `json:"added_at"`
}

type WCSessionRecord struct {
	Topic             string   `json:"topic"`
	PairingTopic      string   `json:"pairing_topic"`
	SymKeyHex         string   `json:"sym_key_hex"`
	PeerName          string   `json:"peer_name"`
	PeerURL           string   `json:"peer_url"`
	PeerIcon          string   `json:"peer_icon"`
	ApprovedAcctsJSON string   `json:"approved_accts_json"`
	ApprovedAccts     []string `json:"-"`
	Expiry            int64    `json:"expiry"`
	CreatedAt         int64    `json:"created_at"`
}

type CacheDB struct {
	mu sync.Mutex
	db *sql.DB
}

func NewCacheDB(dataDir string) (*CacheDB, error) {
	dbPath := filepath.Join(dataDir, "cache.db")
	db, err := sql.Open("sqlite", dbPath+"?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)

	schema := `
	CREATE TABLE IF NOT EXISTS kv_cache (
		cache_key  TEXT PRIMARY KEY,
		payload    TEXT NOT NULL,
		expires_at INTEGER NOT NULL
	);

	CREATE TABLE IF NOT EXISTS evm_chains (
		chain_id    INTEGER PRIMARY KEY,
		config_json TEXT NOT NULL
	);

	CREATE TABLE IF NOT EXISTS transactions (
		hash             TEXT PRIMARY KEY,
		account_id       TEXT NOT NULL,
		chain            TEXT NOT NULL,
		chain_id         INTEGER NOT NULL DEFAULT 0,
		direction        TEXT NOT NULL,
		from_address     TEXT NOT NULL,
		to_address       TEXT NOT NULL,
		amount_display   TEXT NOT NULL,
		fee_display      TEXT NOT NULL,
		status           TEXT NOT NULL,
		nonce            INTEGER NOT NULL DEFAULT 0,
		raw_tx_hex       TEXT NOT NULL DEFAULT '',
		prev_inputs_json TEXT NOT NULL DEFAULT '',
		first_input      TEXT NOT NULL DEFAULT '',
		can_rbf          INTEGER NOT NULL DEFAULT 0,
		created_at       INTEGER NOT NULL,
		updated_at       INTEGER NOT NULL
	);
	CREATE INDEX IF NOT EXISTS idx_tx_account_time ON transactions(account_id, created_at DESC);
	CREATE INDEX IF NOT EXISTS idx_tx_status ON transactions(status);

	CREATE TABLE IF NOT EXISTS custom_tokens (
		id               TEXT PRIMARY KEY,
		chain            TEXT NOT NULL,
		chain_id         INTEGER NOT NULL DEFAULT 0,
		contract_address TEXT NOT NULL,
		symbol           TEXT NOT NULL,
		name             TEXT NOT NULL,
		decimals         INTEGER NOT NULL,
		is_token_2022    INTEGER NOT NULL DEFAULT 0,
		added_at         INTEGER NOT NULL
	);
	CREATE INDEX IF NOT EXISTS idx_tokens_chain ON custom_tokens(chain, chain_id);

	CREATE TABLE IF NOT EXISTS address_book (
		id         TEXT PRIMARY KEY,
		label      TEXT NOT NULL,
		chain      TEXT NOT NULL,
		chain_id   INTEGER NOT NULL DEFAULT 0,
		address    TEXT NOT NULL,
		memo       TEXT NOT NULL DEFAULT '',
		created_at INTEGER NOT NULL,
		updated_at INTEGER NOT NULL,
		UNIQUE(chain, address)
	);
	CREATE INDEX IF NOT EXISTS idx_ab_chain ON address_book(chain);

	CREATE TABLE IF NOT EXISTS wc_sessions (
		topic               TEXT PRIMARY KEY,
		pairing_topic       TEXT NOT NULL DEFAULT '',
		sym_key_hex         TEXT NOT NULL,
		peer_name           TEXT NOT NULL DEFAULT '',
		peer_url            TEXT NOT NULL DEFAULT '',
		peer_icon           TEXT NOT NULL DEFAULT '',
		approved_accts_json TEXT NOT NULL DEFAULT '[]',
		expiry              INTEGER NOT NULL,
		created_at          INTEGER NOT NULL
	);
	CREATE INDEX IF NOT EXISTS idx_wc_sessions_expiry ON wc_sessions(expiry);

	CREATE TABLE IF NOT EXISTS receipts (
		id           TEXT PRIMARY KEY,
		account_id   TEXT NOT NULL,
		chain        TEXT NOT NULL,
		chain_id     INTEGER NOT NULL DEFAULT 0,
		hash         TEXT NOT NULL,
		asset        TEXT NOT NULL DEFAULT '',
		amount       TEXT NOT NULL DEFAULT '',
		from_address TEXT NOT NULL DEFAULT '',
		to_address   TEXT NOT NULL DEFAULT '',
		created_at   INTEGER NOT NULL,
		UNIQUE(account_id, chain, chain_id, hash, asset)
	);
	CREATE INDEX IF NOT EXISTS idx_receipts_account ON receipts(account_id, created_at DESC);

	CREATE TABLE IF NOT EXISTS bitcoin_activity (
		account_id TEXT NOT NULL,
		address    TEXT NOT NULL,
		hash       TEXT NOT NULL,
		net_sats   INTEGER NOT NULL DEFAULT 0,
		created_at INTEGER NOT NULL,
		PRIMARY KEY(account_id, address, hash)
	);

	CREATE TABLE IF NOT EXISTS portfolio_marks (
		id          INTEGER PRIMARY KEY AUTOINCREMENT,
		account_id  TEXT NOT NULL,
		scope       TEXT NOT NULL,
		btc_address TEXT NOT NULL DEFAULT '',
		eth_qty     REAL NOT NULL DEFAULT 0,
		btc_qty     REAL NOT NULL DEFAULT 0,
		sol_qty     REAL NOT NULL DEFAULT 0,
		eth_usd     REAL NOT NULL DEFAULT 0,
		btc_usd     REAL NOT NULL DEFAULT 0,
		sol_usd     REAL NOT NULL DEFAULT 0,
		created_at  INTEGER NOT NULL
	);
	CREATE INDEX IF NOT EXISTS idx_marks_account ON portfolio_marks(account_id, created_at);
	`
	if _, err := db.Exec(schema); err != nil {
		return nil, err
	}

	c := &CacheDB{db: db}
	c.seedDefaultChains()
	_, _ = db.Exec(`DELETE FROM wc_sessions`)
	go c.backgroundCleanup()
	return c, nil
}

func (c *CacheDB) DeleteAllWCSessions() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, err := c.db.Exec(`DELETE FROM wc_sessions`)
	return err
}

func (c *CacheDB) Get(key string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var payload string
	var exp int64
	err := c.db.QueryRow(`SELECT payload, expires_at FROM kv_cache WHERE cache_key = ?`, key).Scan(&payload, &exp)
	if err != nil || time.Now().Unix() > exp {
		return "", false
	}
	return payload, true
}

func (c *CacheDB) Set(key, payload string, ttl time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	exp := time.Now().Add(ttl).Unix()
	_, _ = c.db.Exec(`INSERT OR REPLACE INTO kv_cache(cache_key, payload, expires_at) VALUES(?, ?, ?)`, key, payload, exp)
}

func (c *CacheDB) UpsertTransaction(tx TransactionRecord) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now().Unix()
	if tx.CreatedAt == 0 {
		tx.CreatedAt = now
	}
	tx.UpdatedAt = now
	canRBFInt := 0
	if tx.CanRBF {
		canRBFInt = 1
	}
	_, err := c.db.Exec(`
	INSERT INTO transactions (
		hash, account_id, chain, chain_id, direction, from_address, to_address,
		amount_display, fee_display, status, nonce, raw_tx_hex, prev_inputs_json,
		first_input, can_rbf, created_at, updated_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(hash) DO UPDATE SET
		status = excluded.status,
		fee_display = excluded.fee_display,
		raw_tx_hex = excluded.raw_tx_hex,
		prev_inputs_json = excluded.prev_inputs_json,
		can_rbf = excluded.can_rbf,
		updated_at = excluded.updated_at
	`,
		tx.Hash, tx.AccountID, tx.Chain, tx.ChainID, tx.Direction,
		tx.FromAddress, tx.ToAddress, tx.AmountDisplay, tx.FeeDisplay,
		tx.Status, tx.Nonce, tx.RawTxHex, tx.PrevInputsJSON,
		tx.FirstInput, canRBFInt, tx.CreatedAt, tx.UpdatedAt,
	)
	return err
}

func (c *CacheDB) UpdateTransactionStatus(hash, newStatus string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, err := c.db.Exec(`UPDATE transactions SET status = ?, updated_at = ? WHERE hash = ?`, newStatus, time.Now().Unix(), hash)
	return err
}

func (c *CacheDB) ReplaceTransactionAtomic(oldHash string, newTx TransactionRecord) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	sqlTx, err := c.db.Begin()
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = sqlTx.Rollback()
		}
	}()
	now := time.Now().Unix()
	if _, err = sqlTx.Exec(`UPDATE transactions SET status = 'replaced', updated_at = ? WHERE hash = ?`, now, oldHash); err != nil {
		return err
	}
	if newTx.CreatedAt == 0 {
		newTx.CreatedAt = now
	}
	newTx.UpdatedAt = now
	canRBFInt := 0
	if newTx.CanRBF {
		canRBFInt = 1
	}
	if _, err = sqlTx.Exec(`
	INSERT OR REPLACE INTO transactions (
		hash, account_id, chain, chain_id, direction, from_address, to_address,
		amount_display, fee_display, status, nonce, raw_tx_hex, prev_inputs_json,
		first_input, can_rbf, created_at, updated_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		newTx.Hash, newTx.AccountID, newTx.Chain, newTx.ChainID, newTx.Direction,
		newTx.FromAddress, newTx.ToAddress, newTx.AmountDisplay, newTx.FeeDisplay,
		newTx.Status, newTx.Nonce, newTx.RawTxHex, newTx.PrevInputsJSON,
		newTx.FirstInput, canRBFInt, newTx.CreatedAt, newTx.UpdatedAt,
	); err != nil {
		return err
	}
	return sqlTx.Commit()
}

func (c *CacheDB) ListTransactionsByAccount(accountID string, limit, offset int) ([]TransactionRecord, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if limit <= 0 {
		limit = 50
	}
	rows, err := c.db.Query(`
		SELECT hash, account_id, chain, chain_id, direction, from_address, to_address,
		       amount_display, fee_display, status, nonce, raw_tx_hex, prev_inputs_json,
		       first_input, can_rbf, created_at, updated_at
		FROM transactions WHERE account_id = ? ORDER BY created_at DESC LIMIT ? OFFSET ?
	`, accountID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanTransactions(rows)
}

func (c *CacheDB) ListAllPendingTransactions() ([]TransactionRecord, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	rows, err := c.db.Query(`
		SELECT hash, account_id, chain, chain_id, direction, from_address, to_address,
		       amount_display, fee_display, status, nonce, raw_tx_hex, prev_inputs_json,
		       first_input, can_rbf, created_at, updated_at
		FROM transactions WHERE status = 'pending' ORDER BY created_at ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanTransactions(rows)
}

func scanTransactions(rows *sql.Rows) ([]TransactionRecord, error) {
	var list []TransactionRecord
	for rows.Next() {
		var r TransactionRecord
		var canRBFInt int
		if err := rows.Scan(
			&r.Hash, &r.AccountID, &r.Chain, &r.ChainID, &r.Direction,
			&r.FromAddress, &r.ToAddress, &r.AmountDisplay, &r.FeeDisplay,
			&r.Status, &r.Nonce, &r.RawTxHex, &r.PrevInputsJSON,
			&r.FirstInput, &canRBFInt, &r.CreatedAt, &r.UpdatedAt,
		); err != nil {
			return nil, err
		}
		r.CanRBF = canRBFInt == 1
		list = append(list, r)
	}
	return list, rows.Err()
}

func (c *CacheDB) AddCustomToken(tok CustomTokenRecord) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	normalizedAddr := tok.ContractAddress
	if tok.Chain == "ETH" {
		normalizedAddr = strings.ToLower(strings.TrimSpace(tok.ContractAddress))
	}
	if tok.ID == "" {
		tok.ID = fmt.Sprintf("%s:%d:%s", tok.Chain, tok.ChainID, normalizedAddr)
	}
	if tok.AddedAt == 0 {
		tok.AddedAt = time.Now().Unix()
	}
	is2022Int := 0
	if tok.IsToken2022 {
		is2022Int = 1
	}
	_, err := c.db.Exec(`
		INSERT OR REPLACE INTO custom_tokens (
			id, chain, chain_id, contract_address, symbol, name, decimals, is_token_2022, added_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, tok.ID, tok.Chain, tok.ChainID, normalizedAddr, tok.Symbol, tok.Name, tok.Decimals, is2022Int, tok.AddedAt)
	return err
}

func (c *CacheDB) ListCustomTokens(chain string, chainID uint64) ([]CustomTokenRecord, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	rows, err := c.db.Query(`
		SELECT id, chain, chain_id, contract_address, symbol, name, decimals, is_token_2022, added_at
		FROM custom_tokens WHERE chain = ? AND chain_id = ? ORDER BY added_at ASC
	`, chain, chainID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var tokens []CustomTokenRecord
	for rows.Next() {
		var t CustomTokenRecord
		var is2022Int int
		if err := rows.Scan(&t.ID, &t.Chain, &t.ChainID, &t.ContractAddress, &t.Symbol, &t.Name, &t.Decimals, &is2022Int, &t.AddedAt); err != nil {
			return nil, err
		}
		t.IsToken2022 = is2022Int == 1
		tokens = append(tokens, t)
	}
	return tokens, rows.Err()
}

func (c *CacheDB) UpsertWCSession(rec WCSessionRecord) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if rec.CreatedAt == 0 {
		rec.CreatedAt = time.Now().Unix()
	}
	if rec.ApprovedAcctsJSON == "" {
		raw, err := json.Marshal(rec.ApprovedAccts)
		if err != nil {
			return err
		}
		rec.ApprovedAcctsJSON = string(raw)
	}
	_, err := c.db.Exec(`
		INSERT INTO wc_sessions (
			topic, pairing_topic, sym_key_hex, peer_name, peer_url, peer_icon,
			approved_accts_json, expiry, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(topic) DO UPDATE SET
			sym_key_hex = excluded.sym_key_hex,
			peer_name = excluded.peer_name,
			peer_url = excluded.peer_url,
			peer_icon = excluded.peer_icon,
			approved_accts_json = excluded.approved_accts_json,
			expiry = excluded.expiry
	`, rec.Topic, rec.PairingTopic, rec.SymKeyHex, rec.PeerName, rec.PeerURL, rec.PeerIcon, rec.ApprovedAcctsJSON, rec.Expiry, rec.CreatedAt)
	return err
}

func (c *CacheDB) ListValidWCSessions() ([]WCSessionRecord, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now().Unix()
	_, _ = c.db.Exec(`DELETE FROM wc_sessions WHERE expiry <= ?`, now)
	rows, err := c.db.Query(`
		SELECT topic, pairing_topic, sym_key_hex, peer_name, peer_url, peer_icon,
		       approved_accts_json, expiry, created_at
		FROM wc_sessions WHERE expiry > ? ORDER BY created_at DESC
	`, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var sessions []WCSessionRecord
	for rows.Next() {
		var r WCSessionRecord
		if err := rows.Scan(&r.Topic, &r.PairingTopic, &r.SymKeyHex, &r.PeerName, &r.PeerURL, &r.PeerIcon, &r.ApprovedAcctsJSON, &r.Expiry, &r.CreatedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(r.ApprovedAcctsJSON), &r.ApprovedAccts)
		sessions = append(sessions, r)
	}
	return sessions, rows.Err()
}

func (c *CacheDB) DeleteWCSession(topic string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, err := c.db.Exec(`DELETE FROM wc_sessions WHERE topic = ?`, topic)
	return err
}

func (c *CacheDB) SaveChain(cfg model.ChainConfig) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	_, err = c.db.Exec(`INSERT OR REPLACE INTO evm_chains(chain_id, config_json) VALUES(?, ?)`, cfg.ChainID, string(raw))
	return err
}

func (c *CacheDB) LoadAllChains() ([]model.ChainConfig, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	rows, err := c.db.Query(`SELECT config_json FROM evm_chains ORDER BY chain_id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []model.ChainConfig
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err == nil {
			var cfg model.ChainConfig
			if json.Unmarshal([]byte(raw), &cfg) == nil {
				list = append(list, cfg)
			}
		}
	}
	return list, nil
}

func (c *CacheDB) seedDefaultChains() {
	builtins := []model.ChainConfig{
		{
			ChainID: 1, Name: "Ethereum Mainnet",
			RPCURLs:      []string{"https://eth.llamarpc.com", "https://rpc.ankr.com/eth", "https://ethereum-rpc.publicnode.com"},
			NativeSymbol: "ETH", Decimals: 18, ExplorerURL: "https://etherscan.io",
			IsEIP1559: true, IsBuiltin: true, IsEnabled: true,
		},
		{
			ChainID: 8453, Name: "Base Mainnet",
			RPCURLs:      []string{"https://mainnet.base.org", "https://base-rpc.publicnode.com"},
			NativeSymbol: "ETH", Decimals: 18, ExplorerURL: "https://basescan.org",
			IsEIP1559: true, IsOPStack: true, IsBuiltin: true, IsEnabled: true,
		},
		{
			ChainID: 42161, Name: "Arbitrum One",
			RPCURLs:      []string{"https://arb1.arbitrum.io/rpc", "https://arbitrum-one-rpc.publicnode.com"},
			NativeSymbol: "ETH", Decimals: 18, ExplorerURL: "https://arbiscan.io",
			IsEIP1559: true, IsBuiltin: true, IsEnabled: true,
		},
	}
	c.SeedChains(builtins)
}

// SeedChains inserts any configured EVM chains that are not yet present in SQLite.
func (c *CacheDB) SeedChains(chains []model.ChainConfig) {
	for _, ch := range chains {
		if ch.ChainID == 0 || ch.Name == "" {
			continue
		}
		var exists int
		_ = c.db.QueryRow(`SELECT COUNT(1) FROM evm_chains WHERE chain_id = ?`, ch.ChainID).Scan(&exists)
		if exists == 0 {
			_ = c.SaveChain(ch)
		}
	}
}

func (c *CacheDB) backgroundCleanup() {
	ticker := time.NewTicker(1 * time.Hour)
	for range ticker.C {
		c.mu.Lock()
		cutoff := time.Now().Add(-7 * 24 * time.Hour).Unix()
		_, _ = c.db.Exec(`DELETE FROM kv_cache WHERE expires_at < ?`, cutoff)
		c.mu.Unlock()
	}
}
