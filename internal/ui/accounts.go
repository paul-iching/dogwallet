package ui

import (
	"time"

	"dogwallet/internal/model"
	"dogwallet/internal/ui/pages"
)

func (a *WalletApp) lastAccountLocked() model.AccountMeta {
	return ResolveAccount(a.Accounts, a.Prefs.LastAccountID)
}

func (a *WalletApp) rememberAccountLocked(id string) {
	if id == "" {
		return
	}
	a.Prefs.LastAccountID = id
	if a.cacheDB != nil {
		pages.SaveUserPreferences(a.cacheDB, a.Prefs)
	}
}

func (a *WalletApp) switchAccount(id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.Unlocked || a.SendState.Submitting || a.WCState.PendingProposal != nil || a.WCState.PendingSignReq != nil {
		return
	}
	if a.Page != "accounts" && a.Page != "add-account" {
		return
	}
	if a.Page == "add-account" && a.vaultMgr != nil {
		a.Accounts = a.vaultMgr.GetAccounts()
	}
	for _, acc := range a.Accounts {
		if acc.ID != id {
			continue
		}
		a.GlobalToast = ""
		a.loadAccountDataLocked(acc)
		a.rememberAccountLocked(acc.ID)
		a.Page = "dashboard"
		return
	}
}

func (a *WalletApp) clearAccountInputsLocked() {
	a.accountQuery = ""
	a.addAccount = pages.AddAccountState{Kind: "private_key", Chain: "ETH"}
	a.ImportState = pages.ImportWalletState{Mode: "mnemonic", Chain: "ETH"}
}

func (a *WalletApp) clearSensitiveLocked() {
	a.UnlockPwd = ""
	a.TotalUSD = 0
	a.preflight = nil
	a.SecurityState = pages.SecurityPageState{}
	a.SendState = SendFormState{Chain: "ETH", AssetSymbol: "NATIVE", GasTier: "standard", FeeRateSatVB: "20"}
	a.CreateState = pages.CreateWalletState{}
	a.clearAccountInputsLocked()
	a.GlobalToast = ""
	a.WCState.URIInput = ""
	a.WCState.SignPassword = ""
	a.WCState.PendingProposal = nil
	a.WCState.PendingSignReq = nil
	a.NativeBal = make(map[string]float64)
	if a.HistoryView != nil {
		a.HistoryView.ClearInMemory()
	}
}

func (a *WalletApp) noteUserActivity() {
	a.LastActivity.Store(time.Now().Unix())
}
