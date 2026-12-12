package infra

import (
	"strings"
	"testing"
)

func TestAddressBookAndRecipientGuard(t *testing.T) {
	dir := t.TempDir()
	db, err := NewCacheDB(dir)
	if err != nil {
		t.Fatalf("初始化 CacheDB 失败: %v", err)
	}

	baseDepositAddr := "0x70997970C51812dc3A010C7d01b50e0d17dc79C8"
	saved, _, err := db.UpsertContact(ContactRecord{
		Label:   "Coinbase Base 充值地址",
		Chain:   "ETH",
		ChainID: 8453,
		Address: strings.ToLower(baseDepositAddr),
		Memo:    "仅支持 Base 链 USDC/ETH",
	})
	if err != nil {
		t.Fatalf("保存地址簿联系人失败: %v", err)
	}
	if saved.Address != baseDepositAddr {
		t.Fatalf("保存时未自动规范化为 EIP-55 地址: got %s, want %s", saved.Address, baseDepositAddr)
	}

	report, err := db.InspectRecipientBeforeSend("ETH", 1, baseDepositAddr)
	if err != nil {
		t.Fatalf("地址格式合法，不应返回硬错误: %v", err)
	}
	if report.MatchedContact == nil || !strings.Contains(report.CrossChainAlert, "ChainID=8453") {
		t.Fatalf("期望触发 L2 网络不匹配告警，实际: %+v", report)
	}

	solAddr := "9xQeWvG816bUx9EPjHmaT23yvVM2ZWbrrpZb9PusVFin"
	report2, err2 := db.InspectRecipientBeforeSend("ETH", 1, solAddr)
	if err2 == nil || report2 == nil || !strings.Contains(report2.CrossChainAlert, "SOL") {
		t.Fatalf("期望阻断跨链地址输入并提示 SOL: %+v, err=%v", report2, err2)
	}
}
