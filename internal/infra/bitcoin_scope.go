package infra

import (
	"database/sql"
	"errors"
)

// Store the BIP purpose, whose numeric value is stable across UI ordering.
func (c *CacheDB) BitcoinDefault(accountID string) (uint32, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var purpose uint32
	err := c.db.QueryRow("SELECT purpose FROM bitcoin_preferences WHERE account_id=?", accountID).Scan(&purpose)
	if errors.Is(err, sql.ErrNoRows) {
		return 84, nil
	}
	return purpose, err
}

func (c *CacheDB) SetBitcoinDefault(accountID string, purpose uint32) error {
	if accountID == "" || (purpose != 44 && purpose != 49 && purpose != 84 && purpose != 86) {
		return errors.New("无效 BTC 默认地址类型")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	_, err := c.db.Exec("INSERT INTO bitcoin_preferences(account_id,purpose) VALUES(?,?) ON CONFLICT(account_id) DO UPDATE SET purpose=excluded.purpose", accountID, purpose)
	return err
}

// Bitcoin activity is keyed by address as well as account and hash.
// A single transaction can debit one format and credit another.
func (c *CacheDB) SaveBitcoinActivity(accountID, address string, rows []TransactionRecord) (int, error) {
	if accountID == "" || address == "" {
		return 0, errors.New("缺少 BTC 地址范围")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	tx, err := c.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	added := 0
	for _, r := range rows {
		if r.AccountID != accountID || r.Chain != "BTC" || r.ChainID != 0 || r.Status != "confirmed" || r.Hash == "" || r.CreatedAt <= 0 || !(r.Direction == "in" && r.ToAddress == address || r.Direction == "out" && r.FromAddress == address) {
			return 0, errors.New("BTC 交易与地址不匹配")
		}
		result, e := tx.Exec(`INSERT INTO bitcoin_activity(account_id,address,hash,direction,from_address,to_address,amount_display,created_at)
 VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(account_id,address,hash) DO UPDATE SET
 direction=excluded.direction,from_address=excluded.from_address,to_address=excluded.to_address,amount_display=excluded.amount_display,created_at=excluded.created_at
 WHERE direction<>excluded.direction OR from_address<>excluded.from_address OR to_address<>excluded.to_address OR amount_display<>excluded.amount_display OR created_at<>excluded.created_at`,
			accountID, address, r.Hash, r.Direction, r.FromAddress, r.ToAddress, r.AmountDisplay, r.CreatedAt)
		if e != nil {
			return 0, e
		}
		n, e := result.RowsAffected()
		if e != nil {
			return 0, e
		}
		added += int(n)
	}
	return added, tx.Commit()
}

// ListTransactionsForBitcoinAddress filters BTC before LIMIT/OFFSET.
// Older BTC receipts were account aggregates and cannot be attributed to a
// single address reliably. Preserve them on disk but use scoped activity here.
func (c *CacheDB) ListTransactionsForBitcoinAddress(accountID, address string, limit, offset int) ([]TransactionRecord, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if limit <= 0 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	rows, err := c.db.Query(`
 SELECT t.hash,t.account_id,t.chain,t.chain_id,t.direction,t.from_address,t.to_address,
 t.amount_display,t.fee_display,
 CASE WHEN t.chain='BTC' AND EXISTS(SELECT 1 FROM bitcoin_activity b WHERE b.account_id=t.account_id AND b.address=? AND b.hash=t.hash) THEN 'confirmed' ELSE t.status END AS status,
 t.nonce,t.raw_tx_hex,t.prev_inputs_json,t.first_input,t.can_rbf,t.created_at,t.updated_at
 FROM transactions t WHERE t.account_id=? AND
 (t.chain<>'BTC' OR (?<>'' AND ((t.direction='out' AND t.from_address=?) OR (t.direction='in' AND t.to_address=?))))
 UNION ALL
 SELECT hash,account_id,chain,chain_id,'in',from_address,to_address,amount_display,'','confirmed',0,'','','',0,created_at,created_at
 FROM receipts WHERE account_id=? AND chain<>'BTC'
 UNION ALL
 SELECT b.hash,b.account_id,'BTC',0,b.direction,b.from_address,b.to_address,b.amount_display,'','confirmed',0,'','','',0,b.created_at,b.created_at
 FROM bitcoin_activity b WHERE b.account_id=? AND b.address=? AND NOT EXISTS(
 SELECT 1 FROM transactions t WHERE t.account_id=b.account_id AND t.chain='BTC' AND t.hash=b.hash AND
 ((t.direction='out' AND t.from_address=b.address) OR (t.direction='in' AND t.to_address=b.address)))
 ORDER BY created_at DESC,hash DESC,amount_display DESC LIMIT ? OFFSET ?`,
		address, accountID, address, address, address, accountID, accountID, address, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanTransactions(rows)
}
