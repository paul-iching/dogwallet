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

	exportedMnem, err := mgr.ExportMnemonic("StrongPass123!")
	if err != nil || exportedMnem != mnem {
		t.Fatalf("助记词导出不匹配: err=%v", err)
	}

	if err := mgr.ChangePassword("StrongPass123!", "NewPass456789"); err != nil {
		t.Fatalf("修改密码失败: %v", err)
	}
	if err := mgr.VerifyPassword("StrongPass123!"); err == nil {
		t.Fatal("旧密码应当失效")
	}
	if _, err := mgr.ExportPrivateKey(acc.ID, "ETH", "NewPass456789"); err != nil {
		t.Fatalf("新密码解密私钥失败: %v", err)
	}

	for i := 0; i < 5; i++ {
		_ = mgr.VerifyPassword("WrongPassword")
	}
	reloadedMgr, err := NewManager(dir)
	if err != nil {
		t.Fatalf("重载 Vault 失败: %v", err)
	}
	err = reloadedMgr.VerifyPassword("NewPass456!")
	if err == nil || !strings.Contains(err.Error(), "秒后重试") {
		t.Fatalf("期望重启后仍处于限流锁定状态，实际返回: %v", err)
	}
}
