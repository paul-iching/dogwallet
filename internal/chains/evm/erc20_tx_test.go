package evm

import (
	"math/big"
	"testing"
)

func TestEncodeERC20TransferRejectsZeroAndOverflow(t *testing.T) {
	if _, err := EncodeERC20Transfer("0x0000000000000000000000000000000000000000", big.NewInt(1)); err == nil {
		t.Fatal("期望拦截零地址")
	}
	tooBig := new(big.Int).Lsh(big.NewInt(1), 256)
	if _, err := EncodeERC20Transfer("0x70997970C51812dc3A010C7d01b50e0d17dc79C8", tooBig); err == nil {
		t.Fatal("期望拦截超出 uint256 的金额")
	}
	if _, err := EncodeERC20Transfer("0x70997970C51812dc3A010C7d01b50e0d17dc79C8", big.NewInt(1)); err != nil {
		t.Fatalf("合法 transfer 编码失败: %v", err)
	}
}
