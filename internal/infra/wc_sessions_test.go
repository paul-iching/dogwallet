package infra

import (
	"testing"
	"time"
)

func TestNewCacheDBDeletesPersistedWCSessions(t *testing.T) {
	dir := t.TempDir()
	db, err := NewCacheDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.UpsertWCSession(WCSessionRecord{
		Topic: "t1", PairingTopic: "p1", SymKeyHex: "aa", PeerName: "dapp",
		Expiry: time.Now().Add(time.Hour).Unix(),
	}); err != nil {
		t.Fatal(err)
	}
	got, err := db.ListValidWCSessions()
	if err != nil || len(got) != 1 {
		t.Fatalf("seed session missing: %v %d", err, len(got))
	}
	db2, err := NewCacheDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err = db2.ListValidWCSessions()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("wc_sessions should be wiped on start, got %d", len(got))
	}
}

func TestPendingTransactionPersistsBeforeBroadcast(t *testing.T) {
	db, err := NewCacheDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := db.UpsertTransaction(TransactionRecord{
		Hash: "pending-1", AccountID: "a", Chain: "ETH", ChainID: 1,
		Direction: "out", Status: "pending", AmountDisplay: "1", CreatedAt: time.Now().Unix(),
	}); err != nil {
		t.Fatal(err)
	}
	pending, err := db.ListAllPendingTransactions()
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 1 || pending[0].Hash != "pending-1" {
		t.Fatalf("expected persisted pending tx, got %+v", pending)
	}
}
