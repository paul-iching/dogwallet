package infra

import (
	"encoding/json"
	"math"
	"time"
)

type Deposit struct {
	TransactionRecord
	Asset string
}

func (c *CacheDB) SaveDeposits(rows []Deposit) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	tx, err := c.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	added := 0
	for _, r := range rows {
		res, e := tx.Exec(`INSERT INTO receipts(account_id,chain,chain_id,hash,asset,from_address,to_address,amount_display,created_at)
 VALUES(?,?,?,?,?,?,?,?,?) ON CONFLICT(account_id,chain,chain_id,hash,asset) DO NOTHING`, r.AccountID, r.Chain, r.ChainID, r.Hash, r.Asset, r.FromAddress, r.ToAddress, r.AmountDisplay, r.CreatedAt)
		if e != nil {
			return 0, e
		}
		n, e := res.RowsAffected()
		if e != nil {
			return 0, e
		}
		added += int(n)
	}
	return added, tx.Commit()
}

type Holding struct{ Balance, Price float64 }
type Mark struct {
	Time  int64
	Items map[string]Holding
}
type Point struct {
	Time        int64
	Value, Gain float64
}

// Gain applies each price change to the previous observed position. Transfers
// change the next interval's exposure, never the current interval's profit.
func Performance(marks []Mark, network string) []Point {
	var out []Point
	var prev map[string]Holding
	gain := 0.0
	for _, m := range marks {
		value := 0.0
		count := 0
		delta := 0.0
		for key, h := range m.Items {
			if network != "" && key != network {
				continue
			}
			count++
			value += h.Price * h.Balance
			if old, ok := prev[key]; ok {
				delta += old.Balance * (h.Price - old.Price)
			}
		}
		if count == 0 {
			continue
		}
		gain += delta
		out = append(out, Point{m.Time, value, gain})
		prev = m.Items
	}
	return out
}
func (c *CacheDB) SaveMark(id string, m Mark) error {
	if len(m.Items) == 0 {
		return nil
	}
	for _, h := range m.Items {
		if h.Price <= 0 || h.Balance < 0 || math.IsNaN(h.Price*h.Balance) || math.IsInf(h.Price*h.Balance, 0) {
			return nil
		}
	}
	b, e := json.Marshal(m.Items)
	if e != nil {
		return e
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	// Sample at most once per five minutes unless balances change.
	var stamp int64
	var last string
	if err := c.db.QueryRow("SELECT stamp,payload FROM portfolio_marks WHERE account_id=? ORDER BY stamp DESC LIMIT 1", id).Scan(&stamp, &last); err == nil && m.Time-stamp < 300 {
		var prev map[string]Holding
		if json.Unmarshal([]byte(last), &prev) == nil && len(prev) == len(m.Items) {
			changed := false
			for k, v := range m.Items {
				if old, ok := prev[k]; !ok || v.Balance != old.Balance {
					changed = true
				}
			}
			if !changed {
				return nil
			}
		}
	}
	_, e = c.db.Exec("INSERT OR REPLACE INTO portfolio_marks(account_id,stamp,payload) VALUES(?,?,?)", id, m.Time, string(b))
	if e != nil {
		return e
	}
	_, e = c.db.Exec("DELETE FROM portfolio_marks WHERE account_id=? AND stamp<?", id, m.Time-31*86400)
	return e
}
func (c *CacheDB) Marks(id string, days int) ([]Mark, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	rows, e := c.db.Query("SELECT stamp,payload FROM portfolio_marks WHERE account_id=? AND stamp>=? ORDER BY stamp", id, time.Now().Unix()-int64(days)*86400)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var result []Mark
	for rows.Next() {
		var m Mark
		var raw string
		if e = rows.Scan(&m.Time, &raw); e != nil {
			return nil, e
		}
		if e = json.Unmarshal([]byte(raw), &m.Items); e != nil {
			return nil, e
		}
		result = append(result, m)
	}
	return result, rows.Err()
}
