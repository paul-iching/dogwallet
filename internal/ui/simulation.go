package ui

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"dogwallet/internal/model"
)

const PreflightTTL = 45 * time.Second

const localDraftSummary = "链上预演通过（本地草稿）"

type Preflight struct {
	Chain         string
	ChainID       uint64
	FromAccountID string
	ToAddress     string
	Contract      string
	Amount        string
	Decimals      uint8
	FeeSummary    string
	GasLimit      uint64
	Nonce         uint64
	FeeRateSatVB  int64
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
	if IsLocalDraftSummary(p.FeeSummary) {
		return false
	}
	return p.FromAccountID == acc.ID && p.Chain == chain && p.ChainID == chainID &&
		p.ToAddress == to && p.Amount == amount && p.Contract == contract
}

func IsLocalDraftSummary(s string) bool {
	return strings.TrimSpace(s) == localDraftSummary
}

func GasWithinPreflightCap(estimated, cap uint64) error {
	if cap == 0 {
		return errors.New("缺少预检 Gas 上限")
	}
	if estimated > cap {
		return errors.New("Gas 超过预检上限，已停止广播")
	}
	return nil
}

func FormatEVMPreflight(gas, nonce, chainID uint64) string {
	return fmt.Sprintf("eth_call 通过 · Gas %d · nonce %d · chainId %d", gas, nonce, chainID)
}

func FormatBTCPreflight(inputs int, feeSats, changeSats, feeRate int64) string {
	return fmt.Sprintf("已确认 UTXO 选币：输入 %d · 矿工费 %d sat · 找零 %d sat · %d sat/vB", inputs, feeSats, changeSats, feeRate)
}

func FormatSOLPreflight(units uint64) string {
	return fmt.Sprintf("无签名模拟通过 · compute units %d", units)
}
