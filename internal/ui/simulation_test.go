package ui

import (
	"testing"
	"time"

	"dogwallet/internal/model"
)

func TestPreflightTTL(t *testing.T) {
	acc := model.AccountMeta{ID: "a1"}
	p := &Preflight{
		Chain: "ETH", ChainID: 1, FromAccountID: "a1",
		ToAddress: "0x1", Amount: "1", ExpiresAt: time.Now().Add(PreflightTTL),
	}
	if !p.Valid(time.Now(), acc, "ETH", 1, "0x1", "1", "") {
		t.Fatal("fresh preflight should be valid")
	}
	if p.Valid(time.Now().Add(46*time.Second), acc, "ETH", 1, "0x1", "1", "") {
		t.Fatal("expired preflight should be invalid")
	}
	if p.Valid(time.Now(), acc, "ETH", 1, "", "1", "") {
		t.Fatal("empty recipient should be invalid")
	}
	if p.Valid(time.Now(), model.AccountMeta{ID: "a1", Type: model.AccountWatchOnly}, "ETH", 1, "0x1", "1", "") {
		t.Fatal("watch-only should be invalid")
	}
}
