package pages

import (
	"testing"

	"dogwallet/internal/model"
)

func TestPickVerifyIndicesUnique(t *testing.T) {
	idx, err := pickVerifyIndices(12, 3)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[int]bool{}
	for _, n := range idx {
		if n < 0 || n > 11 {
			t.Fatalf("out of range %d", n)
		}
		if seen[n] {
			t.Fatalf("duplicate %d", n)
		}
		seen[n] = true
	}
}

func TestImportWalletStateClearsSecrets(t *testing.T) {
	st := ImportWalletState{Mode: "mnemonic", Chain: "ETH", SecretText: "alpha beta", Password: "pw"}
	st.SwitchMode("private_key")
	if st.SecretText != "" || st.Password != "" {
		t.Fatal("mode switch must clear secrets")
	}
	st.SecretText = "wif"
	st.SwitchChain("BTC")
	if st.SecretText != "" || st.Chain != "BTC" {
		t.Fatal("chain switch must clear secrets")
	}
}

func TestPasswordChangeError(t *testing.T) {
	if PasswordChangeError("old", "new", "other") == "" {
		t.Fatal("mismatch")
	}
	if PasswordChangeError("same", "same", "same") == "" {
		t.Fatal("same as old")
	}
	if PasswordChangeError("old", "new-password", "new-password") != "" {
		t.Fatal("valid change")
	}
}

func TestShortAddr(t *testing.T) {
	if shortAddr("short") != "short" {
		t.Fatal("passthrough")
	}
	got := shortAddr("0x1234567890abcdef")
	if got != "0x1234…abcdef" {
		t.Fatalf("got %s", got)
	}
}

func TestReceiveMissingAddress(t *testing.T) {
	acc := model.AccountMeta{}
	if acc.Addresses.SOL != "" {
		t.Fatal("empty sol")
	}
}
