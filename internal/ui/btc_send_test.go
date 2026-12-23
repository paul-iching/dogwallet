package ui

import (
	"testing"

	"dogwallet/internal/model"
)

func TestNativeSegWitSendAddressAcceptsNativeDefault(t *testing.T) {
	acc := model.AccountMeta{
		DefaultBTCAddressType: model.BTCNative,
		Addresses: model.AccountAddresses{
			BTC:        "bc1qw508d6qejxtdg4y5r3zarvary0c5xw7kv8f3t4",
			BTCNative:  "bc1qw508d6qejxtdg4y5r3zarvary0c5xw7kv8f3t4",
			BTCTaproot: "bc1p5d7rjq7g6rdk2yhzks9smlaqtedr4dekq08ge8ztwac72sfr9rusxg3297",
			BTCLegacy:  "1BgGZ9tcN4rm9KBzDn7KprQz87SZ26SAMH",
		},
	}
	addr, err := NativeSegWitSendAddress(acc)
	if err != nil || addr != acc.Addresses.BTCNative {
		t.Fatalf("addr=%s err=%v", addr, err)
	}
}

func TestNativeSegWitSendAddressRejectsTaprootAndLegacyDefault(t *testing.T) {
	base := model.AccountAddresses{
		BTCNative:  "bc1qw508d6qejxtdg4y5r3zarvary0c5xw7kv8f3t4",
		BTCTaproot: "bc1p5d7rjq7g6rdk2yhzks9smlaqtedr4dekq08ge8ztwac72sfr9rusxg3297",
		BTCLegacy:  "1BgGZ9tcN4rm9KBzDn7KprQz87SZ26SAMH",
		BTCNested:  "3JvL6YmgAHvSdRgDivoykGcSjxZ5gfcJKX",
	}
	for _, kind := range []model.BTCAddressType{model.BTCTaproot, model.BTCLegacy, model.BTCNested} {
		acc := model.AccountMeta{DefaultBTCAddressType: kind, Addresses: base}
		if _, err := NativeSegWitSendAddress(acc); err == nil {
			t.Fatalf("expected reject for %s", kind)
		}
	}
}
