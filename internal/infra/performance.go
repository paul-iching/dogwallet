package infra

import (
	"time"
)

type PortfolioMark struct {
	AccountID string
	Scope     string
	BTCAddr   string
	ETHQty    float64
	BTCQty    float64
	SOLQty    float64
	ETHUSD    float64
	BTCUSD    float64
	SOLUSD    float64
	CreatedAt int64
}

type YieldPoint struct {
	CreatedAt int64
	MarketUSD float64
	YieldUSD  float64
}

func (c *CacheDB) InsertPortfolioMark(m PortfolioMark) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if m.CreatedAt == 0 {
		m.CreatedAt = time.Now().Unix()
	}
	_, err := c.db.Exec(`
		INSERT INTO portfolio_marks(account_id, scope, btc_address, eth_qty, btc_qty, sol_qty, eth_usd, btc_usd, sol_usd, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.AccountID, m.Scope, m.BTCAddr, m.ETHQty, m.BTCQty, m.SOLQty, m.ETHUSD, m.BTCUSD, m.SOLUSD, m.CreatedAt)
	return err
}

func (c *CacheDB) LastPortfolioMark(accountID, scope, btcAddr string) (*PortfolioMark, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	row := c.db.QueryRow(`
		SELECT account_id, scope, btc_address, eth_qty, btc_qty, sol_qty, eth_usd, btc_usd, sol_usd, created_at
		FROM portfolio_marks WHERE account_id = ? AND scope = ? AND btc_address = ?
		ORDER BY created_at DESC LIMIT 1`, accountID, scope, btcAddr)
	var m PortfolioMark
	if err := row.Scan(&m.AccountID, &m.Scope, &m.BTCAddr, &m.ETHQty, &m.BTCQty, &m.SOLQty, &m.ETHUSD, &m.BTCUSD, &m.SOLUSD, &m.CreatedAt); err != nil {
		return nil, err
	}
	return &m, nil
}

func (c *CacheDB) ListPortfolioMarks(accountID, scope, btcAddr string, since int64) ([]PortfolioMark, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	rows, err := c.db.Query(`
		SELECT account_id, scope, btc_address, eth_qty, btc_qty, sol_qty, eth_usd, btc_usd, sol_usd, created_at
		FROM portfolio_marks WHERE account_id = ? AND scope = ? AND btc_address = ? AND created_at >= ?
		ORDER BY created_at ASC`, accountID, scope, btcAddr, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PortfolioMark
	for rows.Next() {
		var m PortfolioMark
		if err := rows.Scan(&m.AccountID, &m.Scope, &m.BTCAddr, &m.ETHQty, &m.BTCQty, &m.SOLQty, &m.ETHUSD, &m.BTCUSD, &m.SOLUSD, &m.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (c *CacheDB) UpsertReceipt(accountID, chain string, chainID uint64, hash, asset, amount, fromAddr, toAddr string, ts int64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if ts == 0 {
		ts = time.Now().Unix()
	}
	id := accountID + ":" + chain + ":" + hash + ":" + asset
	_, err := c.db.Exec(`
		INSERT OR IGNORE INTO receipts(id, account_id, chain, chain_id, hash, asset, amount, from_address, to_address, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, accountID, chain, chainID, hash, asset, amount, fromAddr, toAddr, ts)
	return err
}

func (c *CacheDB) ListReceipts(accountID string, limit int) ([]TransactionRecord, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if limit <= 0 {
		limit = 50
	}
	rows, err := c.db.Query(`
		SELECT hash, account_id, chain, chain_id, 'in', from_address, to_address, amount, '', 'confirmed', 0, '', '', '', 0, created_at, created_at
		FROM receipts WHERE account_id = ? ORDER BY created_at DESC LIMIT ?`, accountID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []TransactionRecord
	for rows.Next() {
		var r TransactionRecord
		var canRBF int
		if err := rows.Scan(&r.Hash, &r.AccountID, &r.Chain, &r.ChainID, &r.Direction, &r.FromAddress, &r.ToAddress, &r.AmountDisplay, &r.FeeDisplay, &r.Status, &r.Nonce, &r.RawTxHex, &r.PrevInputsJSON, &r.FirstInput, &canRBF, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, err
		}
		list = append(list, r)
	}
	return list, rows.Err()
}

func ComputeYieldCurve(marks []PortfolioMark) []YieldPoint {
	var out []YieldPoint
	var prev *PortfolioMark
	var yield float64
	for i := range marks {
		m := marks[i]
		market := m.ETHQty*m.ETHUSD + m.BTCQty*m.BTCUSD + m.SOLQty*m.SOLUSD
		if prev != nil {
			yield += prev.ETHQty*(m.ETHUSD-prev.ETHUSD) + prev.BTCQty*(m.BTCUSD-prev.BTCUSD) + prev.SOLQty*(m.SOLUSD-prev.SOLUSD)
		}
		out = append(out, YieldPoint{CreatedAt: m.CreatedAt, MarketUSD: market, YieldUSD: yield})
		cp := m
		prev = &cp
	}
	return out
}
