package ui

import (
	"slices"
	"strings"
	"testing"
	"time"

	"dogwallet/internal/bitcoin"
	"dogwallet/internal/infra"
	"dogwallet/internal/model"
	"dogwallet/internal/ui/i18n"
	"dogwallet/internal/vault"

	native "github.com/egoist/mygo/ui"
)

func TestAccountPickerAndUnlock(t *testing.T) {
	a := testWallet()
	dir := t.TempDir()
	var err error
	a.cacheDB, err = infra.NewCacheDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	a.vaultMgr, err = vault.NewManager(dir)
	if err != nil {
		t.Fatal(err)
	}
	const password = "temporary-password"
	words, err := vault.GenerateMnemonic12()
	if err != nil {
		t.Fatal(err)
	}
	main, err := a.vaultMgr.CreateFromMnemonic(words, password)
	if err != nil {
		t.Fatal(err)
	}
	a.Accounts = a.vaultMgr.GetAccounts()
	a.loadAccountDataLocked(main)
	a.selectNetwork("BTC")
	tt := native.NewTester(a.Render, 360, 640)
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("cannot click %q on %q: %v", label, a.Page, err)
		}
		tt.Frame()
	}
	click(main.Name)
	click("添加账户")
	if a.ImportState.Chain != "BTC" {
		t.Fatal("network lost on add")
	}
	a.ImportState.SecretText, a.ImportState.Password = "test secret", "test password"
	click("观察地址")
	if a.ImportState.SecretText != "" || a.ImportState.Password != "" {
		t.Fatal("sensitive fields retained across tabs")
	}
	click("ETH")
	const address = "0x1111111111111111111111111111111111112345"
	a.ImportState.Label = "  观察一  "
	a.ImportState.SecretText, a.ImportState.Password = address, "incorrect"
	click("添加并切换")
	if a.ImportState.ErrorMsg == "" || a.ImportState.SecretText != "" || a.ImportState.Password != "" || len(a.vaultMgr.GetAccounts()) != 1 || a.ActiveAccount.ID != main.ID {
		t.Fatal("failed addition changed accounts or retained credentials")
	}
	a.ImportState.SecretText, a.ImportState.Password = address, password
	click("添加并切换")
	watch := a.ActiveAccount
	if watch.Name != "观察一" || watch.Type != model.AccountWatchOnly || watch.Addresses.ETH != address || a.Page != "dashboard" || a.ReceiveChain != "ETH" || a.networkKey != "" || slices.Contains(tt.Texts(), a.loc.T("nav.send")) {
		t.Fatalf("watch-only account not activated correctly: %s %s", a.Page, a.ImportState.ErrorMsg)
	}
	a.Lock()
	a.vaultMgr, err = vault.NewManager(dir)
	if err != nil {
		t.Fatal(err)
	}
	a.UnlockPwd = password
	tt.Frame()
	tt.ClickAt(180, 396) // Button and title share the same text.
	tt.Frame()
	if a.ActiveAccount.ID != watch.ID {
		t.Fatalf("last selection not restored on %s: %s", a.Page, a.GlobalToast)
	}
	click(watch.Name)
	a.accountQuery = "no such account"
	tt.Frame()
	if slices.Contains(tt.Texts(), main.Name) || !slices.Contains(tt.Texts(), a.loc.T("accounts.empty")) {
		t.Fatal("search did not filter")
	}
	a.accountQuery = main.Addresses.SOL
	tt.Frame()
	click(main.Name)
	if a.ActiveAccount.ID != main.ID || a.accountQuery != "" {
		t.Fatal("selection or search cleanup failed")
	}
	click(main.Name)
	click("添加账户")
	a.ImportState.Label = "日常支付"
	a.ImportState.Password = password
	a.ImportState.SecretText = strings.Repeat("12", 32)
	click("添加并切换")
	if a.ActiveAccount.Type != model.AccountPrivateKey || len(a.Accounts) != 3 || a.ImportState.SecretText != "" || a.ImportState.Password != "" {
		t.Fatalf("key import failed: %s", a.ImportState.ErrorMsg)
	}
	if _, err := a.vaultMgr.ImportWatchWallet("duplicate", model.AccountAddresses{ETH: address}, password); err == nil {
		t.Fatal("duplicate watch account accepted")
	}
	if _, err := a.vaultMgr.ImportWatchWallet("  日常支付 ", model.AccountAddresses{ETH: main.Addresses.ETH}, password); err == nil {
		t.Fatal("duplicate name accepted")
	}
	if err := a.vaultMgr.VerifyPassword(password); err != nil {
		t.Fatal(err)
	}
	a.cacheDB.Set(lastAccountKey, "unknown", time.Hour)
	if a.lastAccountLocked().ID != main.ID {
		t.Fatal("untrusted ID was not discarded")
	}
}

func TestAccountSwitchIsolation(t *testing.T) {
	a := bitcoinDemo()
	var err error
	a.cacheDB, err = infra.NewCacheDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	main := a.ActiveAccount
	other := model.AccountMeta{ID: "other", Name: "Watch", Type: model.AccountWatchOnly, Addresses: model.AccountAddresses{BTC: "watch-address"}}
	a.Accounts = append(a.Accounts, other)
	if err := a.cacheDB.SetBitcoinDefault(main.ID, bitcoin.Taproot.Purpose()); err != nil {
		t.Fatal(err)
	}
	for _, acc := range a.Accounts {
		if err := a.cacheDB.UpsertTransaction(infra.TransactionRecord{AccountID: acc.ID, Hash: acc.ID, Chain: "BTC", Direction: "out", FromAddress: acc.Addresses.BTC, AmountDisplay: "1 BTC", Status: "confirmed"}); err != nil {
			t.Fatal(err)
		}
	}
	a.selectNetwork("BTC")
	a.setPage("accounts")
	a.switchAccount("unknown")
	if a.Page != "accounts" || a.ActiveAccount.ID != main.ID {
		t.Fatal("unknown ID accepted")
	}
	a.SendState = SendFormState{Submitting: true}
	a.switchAccount(other.ID)
	if a.ActiveAccount.ID != main.ID {
		t.Fatal("switch allowed while submitting")
	}
	a.SendState = SendFormState{RecipientInput: "old", review: &review{}, quote: &simulation{}}
	a.stats.points = []infra.Point{{Value: 10}}
	a.switchAccount(other.ID)
	if a.ActiveAccount.ID != other.ID || a.networkKey != "BTC" || a.ReceiveChain != "BTC" || a.ActiveChainID != 0 || a.Page != "network" || !a.HistoryView.HasHash(other.ID) || a.HistoryView.HasHash(main.ID) || len(a.NativeBal) != 0 || len(a.btcBalances) != 0 || len(a.stats.points) != 0 || a.SendState.RecipientInput != "" || a.SendState.review != nil || a.SendState.quote != nil {
		t.Fatal("old account state leaked or supported network lost")
	}
	a.OnTxStatusUpdated(infra.TxUpdateEvent{AccountID: main.ID, Hash: other.ID, Chain: "ETH", Message: "old"})
	if a.GlobalToast != "" {
		t.Fatal("stale transaction notification")
	}
	a.OnTxStatusUpdated(infra.TxUpdateEvent{AccountID: other.ID, Hash: other.ID, Chain: "BTC", Message: "current"})
	if a.GlobalToast != "current" {
		t.Fatal("active account update suppressed")
	}
	a.setPage("accounts")
	a.switchAccount(main.ID)
	if a.ActiveAccount.Addresses.BTC != main.Bitcoin[bitcoin.Taproot] || a.HistoryView.HasHash(other.ID) || a.HistoryView.HasHash(main.ID) {
		t.Fatal("BTC default or history scope was not restored")
	}
	a.setPage("accounts")
	a.setPage("add-account")
	a.ImportState.Password = "test"
	a.accountQuery = "private"
	a.Lock()
	a.switchAccount(other.ID)
	if a.Unlocked || a.ActiveAccount.ID != "" || a.accountQuery != "" || a.ImportState.Password != "" || a.Page != "unlock" {
		t.Fatal("locked state leaked account data")
	}
}

func TestAccountPickerLanguages(t *testing.T) {
	for _, lang := range i18n.SupportedLanguages {
		a := testWallet()
		a.loc.SetLang(lang.Code)
		a.setPage("settings")
		tt := native.NewTester(a.Render, 460, 760)
		tt.Frame()
		if err := tt.Click(a.loc.T("accounts.switch")); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if a.Page != "accounts" {
			t.Fatal("settings entry failed")
		}
		if err := tt.Click("←"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if a.Page != "settings" {
			t.Fatal("lost origin")
		}
	}
}

func TestAccountAddPhraseAndPrivateKey(t *testing.T) {
	const password = "temporary-passphrase"
	a := testWallet()
	dir := t.TempDir()
	var err error
	a.cacheDB, err = infra.NewCacheDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	a.vaultMgr, err = vault.NewManager(dir)
	if err != nil {
		t.Fatal(err)
	}
	first, err := vault.GenerateMnemonic12()
	if err != nil {
		t.Fatal(err)
	}
	second, err := vault.GenerateMnemonic12()
	if err != nil {
		t.Fatal(err)
	}
	main, err := a.vaultMgr.CreateFromMnemonic(first, password)
	if err != nil {
		t.Fatal(err)
	}
	a.Accounts = a.vaultMgr.GetAccounts()
	a.loadAccountDataLocked(main)
	tt := native.NewTester(a.Render, 360, 640)
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("missing control %q on %s", label, a.Page)
		}
		tt.Frame()
	}
	click(main.Name)
	click("添加账户")
	click("导入助记词")
	if a.ImportState.Mode != "mnemonic" || !slices.Contains(tt.Texts(), "升级并添加账户") {
		t.Fatal("migration not explained")
	}
	tt.ClickAt(100, 294)
	tt.Type(second)
	tt.Frame()
	if a.ImportState.SecretText != second || !slices.Contains(tt.Texts(), a.loc.Tf("accounts.count", 12)) {
		t.Fatal("phrase field or count missing")
	}
	a.ImportState.Password = password
	click("导入私钥")
	if a.ImportState.SecretText != "" || a.ImportState.Password != "" {
		t.Fatal("phrase carried over to key input")
	}
	for _, entry := range []struct{ chain, format string }{{"BTC", "WIF"}, {"SOL", "Base58"}, {"ETH", "Hex"}} {
		click(entry.chain)
		if !slices.Contains(tt.Texts(), entry.chain+" 私钥 · "+entry.format) {
			t.Fatal("missing private-key format")
		}
	}
	a.ImportState.SecretText = strings.Repeat("12", 32)
	a.ImportState.Password = password
	click("导入助记词")
	if a.ImportState.SecretText != "" || a.ImportState.Password != "" {
		t.Fatal("key carried over to phrase input")
	}
	a.ImportState.Label = "第二账户"
	a.ImportState.SecretText = second
	a.ImportState.Password = password
	tt.Frame()
	click("升级并添加账户")
	if a.Page != "dashboard" || a.ActiveAccount.ID == main.ID || a.ActiveAccount.Type != model.AccountMnemonic || len(a.Accounts) != 2 || a.ImportState.Password != "" || a.ImportState.SecretText != "" {
		t.Fatal("phrase not added or fields not cleared")
	}
	tt.ClickAt(36, 39)
	tt.Frame()
	click("备份助记词")
	a.SecurityState.VerifyPwd = password
	click("查看助记词")
	if a.SecurityState.RevealedSecret != second {
		t.Fatal("wrong phrase revealed")
	}
	click("←")
	click("←")
	click("第二账户")
	click("添加账户")
	click("导入私钥")
	a.ImportState.Password = password
	a.ImportState.SecretText = strings.Repeat("12", 32)
	click("添加并切换")
	if a.ActiveAccount.Type != model.AccountPrivateKey || len(a.Accounts) != 3 {
		t.Fatal("key addition failed after upgrade")
	}
}
