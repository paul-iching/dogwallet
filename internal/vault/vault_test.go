package vault

import (
	"strings"
	"testing"
)

func TestVaultLifecycleAndRateLimit(t *testing.T) {
	dir := t.TempDir()
	mgr, err := NewManager(dir)
	if err != nil {
		t.Fatalf("初始化 Vault 失败: %v", err)
	}

	mnem, err := GenerateMnemonic12()
	if err != nil {
		t.Fatalf("生成助记词失败: %v", err)
	}

	acc, err := mgr.CreateFromMnemonic(mnem, "StrongPass123!")
	if err != nil {
		t.Fatalf("创建钱包失败: %v", err)
	}

	exportedMnem, err := mgr.ExportMnemonic(acc.ID, "StrongPass123!")
	if err != nil || exportedMnem != mnem {
		t.Fatalf("助记词导出不匹配: err=%v", err)
	}

	if err := mgr.ChangePassword("StrongPass123!", "NewTestPass456!"); err != nil {
		t.Fatalf("修改密码失败: %v", err)
	}
	if err := mgr.VerifyPassword("StrongPass123!"); err == nil {
		t.Fatal("旧密码应当失效")
	}
	if _, err := mgr.ExportPrivateKey(acc.ID, "ETH", "NewTestPass456!"); err != nil {
		t.Fatalf("新密码解密私钥失败: %v", err)
	}

	for i := 0; i < 5; i++ {
		_ = mgr.VerifyPassword("WrongPassword")
	}
	reloadedMgr, err := NewManager(dir)
	if err != nil {
		t.Fatalf("重载 Vault 失败: %v", err)
	}
	err = reloadedMgr.VerifyPassword("NewTestPass456!")
	if err == nil || !strings.Contains(err.Error(), "秒后重试") {
		t.Fatalf("期望重启后仍处于限流锁定状态，实际返回: %v", err)
	}
}

func TestMnemonicRecoveryAndOverwriteProtection(t *testing.T) {
	mnemonic := "abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon about"
	dir := t.TempDir()
	first, err := NewManager(dir)
	if err != nil {
		t.Fatal(err)
	}
	acc, err := first.CreateFromMnemonic(mnemonic, "test-password")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := first.CreateFromMnemonic(mnemonic, "another-password"); err == nil {
		t.Fatal("existing vault must not be overwritten")
	}
	reopened, err := NewManager(dir)
	if err != nil {
		t.Fatal(err)
	}
	if accounts := reopened.GetAccounts(); len(accounts) != 1 || accounts[0].ID != acc.ID {
		t.Fatal("existing account changed")
	}
	restored, err := NewManager(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	other, err := restored.CreateFromMnemonic(mnemonic, "another-password")
	if err != nil {
		t.Fatal(err)
	}
	if acc.Addresses != other.Addresses {
		t.Fatal("all three addresses must be recoverable")
	}
}
