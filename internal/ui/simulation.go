package ui

import (
	"time"

	"dogwallet/internal/model"
)

const PreflightTTL = 45 * time.Second

type Preflight struct {
	Chain         string
	ChainID       uint64
	FromAccountID string
	ToAddress     string
	Contract      string
	Amount        string
	Decimals      uint8
	FeeSummary    string
	ExpiresAt     time.Time
	CreatedAt     time.Time
}

func (p *Preflight) Valid(now time.Time, acc model.AccountMeta, chain string, chainID uint64, to, amount, contract string) bool {
	if p == nil {
		return false
	}
	if acc.Type == model.AccountWatchOnly {
		return false
	}
	if acc.ID == "" || to == "" || amount == "" {
		return false
	}
	if now.After(p.ExpiresAt) {
		return false
	}
	return p.FromAccountID == acc.ID && p.Chain == chain && p.ChainID == chainID &&
		p.ToAddress == to && p.Amount == amount && p.Contract == contract
}
