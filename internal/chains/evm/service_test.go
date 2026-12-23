package evm

import (
	"math/big"
	"testing"
)

func TestValidateHTTPSRPCURL(t *testing.T) {
	if err := validateHTTPSRPCURL("http://rpc.example"); err == nil {
		t.Fatal("期望拒绝明文 HTTP")
	}
	if err := validateHTTPSRPCURL("https://user:pass@rpc.example"); err == nil {
		t.Fatal("期望拒绝带凭据的 RPC")
	}
	if err := validateHTTPSRPCURL("https://rpc.example/path#frag"); err == nil {
		t.Fatal("期望拒绝 fragment")
	}
	if err := validateHTTPSRPCURL("https://rpc.example"); err != nil {
		t.Fatalf("合法 HTTPS 被拒绝: %v", err)
	}
}

func TestValidateETHSendInputs(t *testing.T) {
	one := big.NewInt(1)
	if err := validateETHSendInputs(1, "0x0000000000000000000000000000000000000000", one, nil); err == nil {
		t.Fatal("期望拦截零地址")
	}
	tooBig := new(big.Int).Lsh(big.NewInt(1), 256)
	if err := validateETHSendInputs(1, "0x70997970C51812dc3A010C7d01b50e0d17dc79C8", tooBig, nil); err == nil {
		t.Fatal("期望拦截超大金额")
	}
	if err := validateETHSendInputs(1, "0x70997970C51812dc3A010C7d01b50e0d17dc79C8", one, nil); err != nil {
		t.Fatalf("合法输入被拒绝: %v", err)
	}
}
