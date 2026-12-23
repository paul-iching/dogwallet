package pages

import (
	"testing"

	"dogwallet/internal/model"
)

func TestAccountMatchesQuery(t *testing.T) {
	acc := model.AccountMeta{
		Name:      "储蓄",
		Addresses: model.AccountAddresses{ETH: "0xABCDEF000001", BTC: "bc1qxyz", SOL: "So111"},
	}
	if !AccountMatchesQuery(acc, "") {
		t.Fatal("empty query matches all")
	}
	if !AccountMatchesQuery(acc, "储蓄") {
		t.Fatal("name")
	}
	if !AccountMatchesQuery(acc, "0xabcdef") {
		t.Fatal("eth case-insensitive")
	}
	if AccountMatchesQuery(acc, "missing") {
		t.Fatal("no match")
	}
}

func TestAddAccountStateClearsSecretsOnSwitch(t *testing.T) {
	st := AddAccountState{Kind: "private_key", Chain: "ETH", SecretText: "deadbeef", Password: "pw"}
	st.SwitchKind("mnemonic")
	if st.SecretText != "" || st.Password != "" || st.Kind != "mnemonic" {
		t.Fatalf("kind switch leftover: %+v", st)
	}
	st.SecretText = "phrase"
	st.Password = "pw"
	st.SwitchChain("BTC")
	if st.SecretText != "" || st.Password != "" || st.Chain != "BTC" {
		t.Fatalf("chain switch leftover: %+v", st)
	}
	st.SecretText = "keep"
	st.SwitchKind("mnemonic")
	if st.SecretText != "keep" {
		t.Fatal("same kind should keep draft")
	}
}
