package chains

import (
	"encoding/hex"
	"strings"
	"testing"

	"github.com/btcsuite/btcd/btcec/v2"
	"github.com/btcsuite/btcd/btcutil"
	"github.com/btcsuite/btcd/chaincfg"
	"github.com/gagliardetto/solana-go"
)

func TestValidateAndNormalizeAddress(t *testing.T) {
	validChecksummed := "0x70997970C51812dc3A010C7d01b50e0d17dc79C8"
	if res, err := ValidateAndNormalizeAddress("ETH", validChecksummed, nil); err != nil || res.Normalized != validChecksummed {
		t.Fatalf("合法 EIP-55 地址校验失败: %v", err)
	}
	tampered := "0x70997970C51812dc3A010C7d01b50e0d17dc79c8"
	if _, err := ValidateAndNormalizeAddress("ETH", tampered, nil); err == nil || !strings.Contains(err.Error(), "EIP-55") {
		t.Fatalf("期望拦截 EIP-55 篡改地址: %v", err)
	}
	if _, err := ValidateAndNormalizeAddress("BTC", "bc1qw508d6qejxtdg4y5r3zarvary0c5xw7kv8f3t4", &chaincfg.MainNetParams); err != nil {
		t.Fatalf("合法主网 Bech32 地址失败: %v", err)
	}
	owner := solana.MustPublicKeyFromBase58("9xQeWvG816bUx9EPjHmaT23yvVM2ZWbrrpZb9PusVFin")
	mint := solana.MustPublicKeyFromBase58("EPjFWdd5AufqSSqeM2qN1xzybapC8G4wEGGkZwyTDt1v")
	pda, _, _ := solana.FindAssociatedTokenAddress(owner, mint)
	if res, err := ValidateAndNormalizeAddress("SOL", pda.String(), nil); err != nil || !res.IsPDA {
		t.Fatalf("期望识别出 PDA 地址: %+v, err=%v", res, err)
	}
}

func TestValidateETHRejectsZeroAddress(t *testing.T) {
	if _, err := ValidateAndNormalizeAddress("ETH", "0x0000000000000000000000000000000000000000", nil); err == nil {
		t.Fatal("期望拦截 ETH 零地址")
	}
}

func TestValidateBTCRejectsRawPubKey(t *testing.T) {
	privBytes, _ := hex.DecodeString("1111111111111111111111111111111111111111111111111111111111111111")
	priv, _ := btcec.PrivKeyFromBytes(privBytes)
	raw, err := btcutil.NewAddressPubKey(priv.PubKey().SerializeCompressed(), &chaincfg.MainNetParams)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ValidateAndNormalizeAddress("BTC", raw.String(), &chaincfg.MainNetParams); err == nil {
		t.Fatal("期望拦截 Bitcoin 原始公钥")
	}
}
