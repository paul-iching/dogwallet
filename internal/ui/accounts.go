package ui

import (
	"time"

	"dogwallet/internal/model"
	"dogwallet/internal/ui/pages"
)

const lastAccountKey = "wallet:last-account:v1"

// The cache is only a preference. Resolve it against the verified vault.
func (a *WalletApp) lastAccountLocked() model.AccountMeta {
	if a.cacheDB != nil {
		if id, ok := a.cacheDB.Get(lastAccountKey); ok {
			for _, acc := range a.Accounts {
				if acc.ID == id {
					return acc
				}
			}
		}
	}
	return a.Accounts[0]
}

func (a *WalletApp) switchAccount(id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.Unlocked || (a.Page != "accounts" && a.Page != "add-account") ||
		a.SendState.Submitting || a.WCState.PendingProposal != nil || a.WCState.PendingSignReq != nil {
		return
	}
	if a.Page == "add-account" {
		a.Accounts = a.vaultMgr.GetAccounts()
	}
	for _, acc := range a.Accounts {
		if id != acc.ID {
			continue
		}
		key := a.networkKey
		a.GlobalToast = ""
		a.loadAccountDataLocked(acc)
		if key != "" {
			a.selectNetworkLocked(key)
		}
		if a.cacheDB != nil {
			a.cacheDB.Set(lastAccountKey, id, 100*365*24*time.Hour)
		}
		return
	}
}

func (a *WalletApp) closeAccounts() {
	a.mu.Lock()
	origin := a.accountOrigin
	a.mu.Unlock()
	if origin == "settings" {
		a.setPage("settings")
		return
	}
	a.returnHome()
}

func (a *WalletApp) clearAccountInputsLocked() {
	a.accountName, a.accountQuery, a.accountOrigin = "", "", ""
	a.ImportState = pages.ImportWalletState{Mode: "mnemonic", Chain: "ETH"}
}
