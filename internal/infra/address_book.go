package infra

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"dogwallet/internal/chains"

	"github.com/google/uuid"
)

type ContactRecord struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Chain     string `json:"chain"`
	ChainID   uint64 `json:"chain_id"`
	Address   string `json:"address"`
	Memo      string `json:"memo"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
}

type RecipientGuardReport struct {
	NormalizedAddress string
	MatchedContact    *ContactRecord
	CrossChainAlert   string
	AddressWarning    string
}

func (c *CacheDB) UpsertContact(rec ContactRecord) (*ContactRecord, string, error) {
	label := strings.TrimSpace(rec.Label)
	if label == "" {
		return nil, "", errors.New("联系人名称不能为空")
	}
	chain := strings.ToUpper(strings.TrimSpace(rec.Chain))
	valRes, err := chains.ValidateAndNormalizeAddress(chain, rec.Address, nil)
	if err != nil {
		return nil, "", err
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	now := time.Now().Unix()
	if rec.ID == "" {
		rec.ID = uuid.NewString()
	}
	if rec.CreatedAt == 0 {
		rec.CreatedAt = now
	}
	rec.UpdatedAt = now
	rec.Label = label
	rec.Chain = chain
	rec.Address = valRes.Normalized
	rec.Memo = strings.TrimSpace(rec.Memo)

	_, err = c.db.Exec(`
		INSERT INTO address_book (
			id, label, chain, chain_id, address, memo, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(chain, address) DO UPDATE SET
			label = excluded.label,
			chain_id = excluded.chain_id,
			memo = excluded.memo,
			updated_at = excluded.updated_at
	`, rec.ID, rec.Label, rec.Chain, rec.ChainID, rec.Address, rec.Memo, rec.CreatedAt, rec.UpdatedAt)
	if err != nil {
		return nil, "", fmt.Errorf("保存联系人失败: %w", err)
	}
	return &rec, valRes.Warning, nil
}

func (c *CacheDB) ListContacts(chain string, keyword string) ([]ContactRecord, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	chain = strings.ToUpper(strings.TrimSpace(chain))
	kw := "%" + strings.TrimSpace(keyword) + "%"

	var (
		rows *sql.Rows
		err  error
	)
	if chain != "" {
		rows, err = c.db.Query(`
			SELECT id, label, chain, chain_id, address, memo, created_at, updated_at
			FROM address_book WHERE chain = ? AND (label LIKE ? OR address LIKE ? OR memo LIKE ?)
			ORDER BY updated_at DESC
		`, chain, kw, kw, kw)
	} else {
		rows, err = c.db.Query(`
			SELECT id, label, chain, chain_id, address, memo, created_at, updated_at
			FROM address_book WHERE label LIKE ? OR address LIKE ? OR memo LIKE ?
			ORDER BY updated_at DESC
		`, kw, kw, kw)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []ContactRecord
	for rows.Next() {
		var r ContactRecord
		if err := rows.Scan(&r.ID, &r.Label, &r.Chain, &r.ChainID, &r.Address, &r.Memo, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, err
		}
		list = append(list, r)
	}
	return list, rows.Err()
}

func (c *CacheDB) DeleteContact(id string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, err := c.db.Exec(`DELETE FROM address_book WHERE id = ?`, id)
	return err
}

func (c *CacheDB) InspectRecipientBeforeSend(currentChain string, currentChainID uint64, rawRecipient string) (*RecipientGuardReport, error) {
	currentChain = strings.ToUpper(strings.TrimSpace(currentChain))
	valRes, err := chains.ValidateAndNormalizeAddress(currentChain, rawRecipient, nil)
	if err != nil {
		if actualChain, detErr := chains.DetectAddressChain(rawRecipient, nil); detErr == nil && actualChain != currentChain {
			return &RecipientGuardReport{
				CrossChainAlert: fmt.Sprintf("跨链误转拦截：当前处于 %s 网络，但输入的是 %s 地址", currentChain, actualChain),
			}, fmt.Errorf("地址所属链 (%s) 与当前发送网络 (%s) 不匹配", actualChain, currentChain)
		}
		return nil, err
	}

	report := &RecipientGuardReport{
		AddressWarning:    valRes.Warning,
		NormalizedAddress: valRes.Normalized,
	}

	c.mu.Lock()
	var rec ContactRecord
	scanErr := c.db.QueryRow(`
		SELECT id, label, chain, chain_id, address, memo, created_at, updated_at
		FROM address_book WHERE chain = ? AND address = ?
	`, currentChain, valRes.Normalized).Scan(
		&rec.ID, &rec.Label, &rec.Chain, &rec.ChainID,
		&rec.Address, &rec.Memo, &rec.CreatedAt, &rec.UpdatedAt,
	)
	c.mu.Unlock()

	if scanErr == nil {
		report.MatchedContact = &rec
		if currentChain == "ETH" && rec.ChainID > 0 && currentChainID > 0 && rec.ChainID != currentChainID {
			report.CrossChainAlert = fmt.Sprintf(
				"网络不匹配警告：联系人「%s」限定接收网络 ChainID=%d，当前正在 ChainID=%d 上发送",
				rec.Label, rec.ChainID, currentChainID,
			)
		}
	}
	return report, nil
}
