package ui

import (
	"errors"
	"strings"
	"testing"
	"time"

	"dogwallet/internal/infra"
	"dogwallet/internal/model"
)

func TestValidateBroadcastHashRejectsPlaceholder(t *testing.T) {
	if err := ValidateBroadcastHash(""); err == nil {
		t.Fatal("empty hash must be rejected")
	}
	if err := ValidateBroadcastHash("pending-" + "123"); err == nil {
		t.Fatal("placeholder pending-* hash must be rejected")
	}
	if err := ValidateBroadcastHash("  0xabc  "); err != nil {
		t.Fatalf("real hash rejected: %v", err)
	}
}

func TestCommitSignedOutboundPersistFailureSkipsBroadcastAndTrack(t *testing.T) {
	var broadcasted, tracked bool
	_, err := CommitSignedOutbound(
		func(SignedOutbound) error { return errors.New("db down") },
		func(SignedOutbound) error { broadcasted = true; return nil },
		func(SignedOutbound) { tracked = true },
		SignedOutbound{Hash: "0xreal", Chain: "ETH", ChainID: 1, From: "0xfrom"},
	)
	if err == nil || err.Error() != "db down" {
		t.Fatalf("expected persist error, got %v", err)
	}
	if broadcasted {
		t.Fatal("must not broadcast when pending write fails")
	}
	if tracked {
		t.Fatal("must not register tracker when pending write fails")
	}
}

func TestCommitSignedOutboundTracksOnlyAfterBroadcast(t *testing.T) {
	var persisted, broadcasted, tracked string
	res, err := CommitSignedOutbound(
		func(tx SignedOutbound) error { persisted = tx.Hash; return nil },
		func(tx SignedOutbound) error { broadcasted = tx.Hash; return nil },
		func(tx SignedOutbound) { tracked = tx.Hash },
		SignedOutbound{Hash: "solsig", Chain: "SOL", From: "So1", CreatedAt: 42},
	)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Persisted || !res.Broadcasted {
		t.Fatalf("result=%+v", res)
	}
	if persisted != "solsig" || broadcasted != "solsig" || tracked != "solsig" {
		t.Fatalf("persist=%s broadcast=%s track=%s", persisted, broadcasted, tracked)
	}
}

func TestCommitSignedOutboundBroadcastFailureStillPersistedNotTracked(t *testing.T) {
	var tracked bool
	res, err := CommitSignedOutbound(
		func(SignedOutbound) error { return nil },
		func(SignedOutbound) error { return errors.New("timeout") },
		func(SignedOutbound) { tracked = true },
		SignedOutbound{Hash: "btctxid", Chain: "BTC"},
	)
	if err == nil || !res.Persisted || res.Broadcasted {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	if tracked {
		t.Fatal("unknown broadcast result must not Track")
	}
}

func TestPendingRecordUsesRealHash(t *testing.T) {
	acc := model.AccountMeta{ID: "a1", Addresses: model.AccountAddresses{ETH: "0xfrom"}}
	rec := PendingRecordFromSigned(acc, SignedOutbound{
		Hash: "0xdeadbeef", Chain: "ETH", ChainID: 1, From: "0xfrom", To: "0xto",
		Amount: "1.5", Nonce: 9, CreatedAt: 100,
	})
	if rec.Hash != "0xdeadbeef" || strings.HasPrefix(rec.Hash, "pending-") {
		t.Fatalf("hash=%s", rec.Hash)
	}
	if rec.Status != "pending" || rec.Nonce != 9 || rec.FromAddress != "0xfrom" {
		t.Fatalf("record=%+v", rec)
	}
}

func TestTrackedTxFromSigned(t *testing.T) {
	tx := TrackedTxFromSigned(SignedOutbound{
		Hash: "h", Chain: "ETH", ChainID: 1, From: "0x1", Nonce: 3, FirstInput: "in", CreatedAt: 7,
	})
	if tx != (infra.TrackedTx{Hash: "h", Chain: "ETH", ChainID: 1, FromAddress: "0x1", Nonce: 3, FirstInput: "in", CreatedAt: 7}) {
		t.Fatalf("got %+v", tx)
	}
}

func TestCommitSignedOutboundRejectsPlaceholderBeforePersist(t *testing.T) {
	var persisted bool
	_, err := CommitSignedOutbound(
		func(SignedOutbound) error { persisted = true; return nil },
		func(SignedOutbound) error { return nil },
		nil,
		SignedOutbound{Hash: "pending-" + time.Now().Format("150405")},
	)
	if err == nil || persisted {
		t.Fatalf("placeholder must not be written, err=%v persisted=%v", err, persisted)
	}
}
