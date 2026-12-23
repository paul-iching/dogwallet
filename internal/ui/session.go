package ui

import (
	"strings"

	"dogwallet/internal/model"
)

const hiddenAmount = "****"

// ResolveAccount returns the vault account matching lastID, or the first account.
func ResolveAccount(accounts []model.AccountMeta, lastID string) model.AccountMeta {
	if lastID != "" {
		for _, acc := range accounts {
			if acc.ID == lastID {
				return acc
			}
		}
	}
	if len(accounts) == 0 {
		return model.AccountMeta{}
	}
	return accounts[0]
}

// SenderAddress is the from-address persisted for an outgoing transfer.
func SenderAddress(acc model.AccountMeta, chain string) string {
	switch chain {
	case "BTC":
		return acc.ActiveBTCAddress()
	case "SOL":
		return acc.Addresses.SOL
	default:
		return acc.Addresses.ETH
	}
}

// MaskDisplay hides amounts and valuations when the user toggled hide-balance.
func MaskDisplay(s string, hidden bool) string {
	if hidden {
		return hiddenAmount
	}
	return s
}

// IdleShouldLock reports whether an idle timer should lock, including create/import
// screens that still hold a mnemonic or private key.
func IdleShouldLock(unlocked bool, page string, lastActivityUnix, lockMinutes int64, nowUnix int64) bool {
	if lockMinutes <= 0 || lastActivityUnix <= 0 {
		return false
	}
	sensitive := unlocked || page == "create" || page == "import"
	if !sensitive {
		return false
	}
	return nowUnix-lastActivityUnix >= lockMinutes*60
}

func busyForWalletConnect(unlocked bool, page string, pendingProposal, pendingSign bool) bool {
	return !unlocked || pendingProposal || pendingSign ||
		page == "security" || page == "send" || page == "accounts" || page == "add-account"
}

func canSignWalletConnect(acc model.AccountMeta) bool {
	return acc.Type != model.AccountWatchOnly && strings.TrimSpace(acc.Addresses.ETH) != ""
}

func enabledEVMChainIDs(chains []model.ChainConfig, active uint64) []uint64 {
	ids := make([]uint64, 0, len(chains)+1)
	seen := map[uint64]bool{}
	if active != 0 {
		ids = append(ids, active)
		seen[active] = true
	}
	for _, ch := range chains {
		if !ch.IsEnabled || ch.ChainID == 0 || seen[ch.ChainID] {
			continue
		}
		ids = append(ids, ch.ChainID)
		seen[ch.ChainID] = true
	}
	if len(ids) == 0 && active != 0 {
		return []uint64{active}
	}
	return ids
}
