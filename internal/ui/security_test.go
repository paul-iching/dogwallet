package ui

import (
	"slices"
	"testing"

	"dogwallet/internal/infra"
	"dogwallet/internal/model"
	"dogwallet/internal/ui/i18n"
	"dogwallet/internal/ui/pages"
	"dogwallet/internal/vault"

	native "github.com/egoist/mygo/ui"
)

func TestAvatarPasswordAndBackupFlow(t *testing.T) {
	const old = "test-wallet-pass"
	const next = "next-wallet-pass"
	a := testWallet()
	dir := t.TempDir()
	var err error
	a.vaultMgr, err = vault.NewManager(dir)
	if err != nil {
		t.Fatal(err)
	}
	a.cacheDB, err = infra.NewCacheDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	words, err := vault.GenerateMnemonic12()
	if err != nil {
		t.Fatal(err)
	}
	acc, err := a.vaultMgr.CreateFromMnemonic(words, old)
	if err != nil {
		t.Fatal(err)
	}
	a.ActiveAccount, a.Accounts = acc, []model.AccountMeta{acc}
	tt := native.NewTester(a.Render, 360, 640)
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if e := tt.Click(label); e != nil {
			t.Fatalf("control not reachable: %s", label)
		}
		tt.Frame()
	}
	// Click the center of the avatar itself, not the nearby title or network control.
	tt.ClickAt(36, 39)
	tt.Frame()
	st := &a.SecurityState
	if a.Page != "security" || st.Section != pages.SecurityHome || slices.Contains(tt.Texts(), "当前解锁密码") {
		t.Fatal("avatar must open the security overview")
	}
	click("自动锁屏")
	click("15")
	if pages.LoadUserPreferences(a.cacheDB).AutoLockMinutes != 15 {
		t.Fatal("timeout did not persist")
	}
	click("修改解锁密码")
	if st.Section != pages.SecurityPassword || slices.Contains(tt.Texts(), "导出私钥") {
		t.Fatal("mixed password and export controls")
	}
	st.OldPwd, st.NewPwd, st.ConfirmNewPwd = old, next, "typo"
	click("保存新密码")
	if st.StatusMsg != a.loc.T("security.mismatch") {
		t.Fatal("missing mismatch feedback")
	}
	click("←")
	if *st != (pages.SecurityPageState{Chain: "ETH"}) {
		t.Fatal("back retained sensitive input")
	}
	click("修改解锁密码")
	st.OldPwd, st.NewPwd, st.ConfirmNewPwd = "wrong", next, next
	click("保存新密码")
	if st.StatusMsg == "" || st.OldPwd != "" || st.NewPwd != "" || st.ConfirmNewPwd != "" {
		t.Fatal("failed verification retained password")
	}
	click("←")
	click("修改解锁密码")
	for _, field := range []struct {
		label, value string
	}{
		{"当前解锁密码", old},
		{"新密码", next},
		{"确认新密码", next},
	} {
		r, ok := tt.Find(field.label)
		if !ok {
			t.Fatalf("missing %s in %v", field.label, tt.Texts())
		}
		// Click the input below the label rather than a hardcoded Y, which
		// drifts when captions (e.g. the 12-character hint) change layout.
		tt.ClickAt(r.X+78, r.Y+r.H+26)
		tt.Type(field.value)
		tt.Frame()
	}
	if st.OldPwd != old || st.NewPwd != next || st.ConfirmNewPwd != next {
		t.Fatal("password inputs not reachable")
	}
	click("保存新密码")
	if st.Section != pages.SecurityHome || !slices.Contains(tt.Texts(), "解锁密码已更新") || st.OldPwd != "" || st.NewPwd != "" || st.ConfirmNewPwd != "" {
		t.Fatal("password change did not return to a clean overview")
	}
	reopened, e := vault.NewManager(dir)
	if e != nil || reopened.VerifyPassword(old) == nil || reopened.VerifyPassword(next) != nil || reopened.GetAccounts()[0].Addresses != acc.Addresses {
		t.Fatal("password change not durable or identity changed")
	}
	click("备份助记词")
	if slices.Contains(tt.Texts(), "导出 ETH 私钥") || st.RevealedSecret != "" {
		t.Fatal("secret revealed before authentication")
	}
	st.VerifyPwd = next
	click("查看助记词")
	if st.RevealedSecret != words || st.VerifyPwd != "" {
		t.Fatal("cannot view mnemonic with updated password")
	}
	click("←")
	if st.RevealedSecret != "" || st.ExpireAtUnix != 0 || slices.Contains(tt.Texts(), words) {
		t.Fatal("left mnemonic visible")
	}
	click("导出私钥")
	st.VerifyPwd = next
	click("安全中心")
	if st.Section != pages.SecurityHome || st.VerifyPwd != "" {
		t.Fatal("tab did not clear export state")
	}
	click("立即锁屏")
	if a.Unlocked || a.Page != "unlock" {
		t.Fatal("lock from overview")
	}
}

func TestNetworkAvatarAndSecurityLanguages(t *testing.T) {
	for _, lang := range i18n.SupportedLanguages {
		a := testWallet()
		a.loc.SetLang(lang.Code)
		a.ActiveAccount.Type = model.AccountWatchOnly
		a.selectNetwork("BTC")
		tt := native.NewTester(a.Render, 360, 640)
		tt.Frame()
		tt.ClickAt(36, 39)
		tt.Frame()
		if a.Page != "security" || a.SecurityState.Chain != "BTC" || slices.Contains(tt.Texts(), a.loc.T("security.key")) || slices.Contains(tt.Texts(), a.loc.T("security.seed")) {
			t.Fatal("watch account exposed export menu or lost network")
		}
		if e := tt.Click("←"); e != nil {
			t.Fatal(e)
		}
		tt.Frame()
		if a.Page != "network" || a.networkKey != "BTC" {
			t.Fatal("back lost network")
		}
	}
}
