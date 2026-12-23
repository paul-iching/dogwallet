package infra

import (
	"fmt"
	"testing"
	"time"
)

func TestBitcoinDefaultPersistenceAndScope(t *testing.T) {
	dir := t.TempDir()
	c, err := NewCacheDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	if p, e := c.BitcoinDefault("a"); e != nil || p != 84 {
		t.Fatal(p, e)
	}
	if err = c.SetBitcoinDefault("a", 86); err != nil {
		t.Fatal(err)
	}
	if err = c.SetBitcoinDefault("b", 49); err != nil {
		t.Fatal(err)
	}
	if c.SetBitcoinDefault("a", 999) == nil {
		t.Fatal("invalid purpose")
	}
	reopened, err := NewCacheDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	for account, want := range map[string]uint32{"a": 86, "b": 49, "c": 84} {
		if p, e := reopened.BitcoinDefault(account); e != nil || p != want {
			t.Fatal(account, p, e)
		}
	}
}

func TestBitcoinHistoryFiltersBeforePagination(t *testing.T) {
	c, err := NewCacheDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	save := func(tx TransactionRecord) {
		t.Helper()
		if err := c.UpsertTransaction(tx); err != nil {
			t.Fatal(err)
		}
	}
	save(TransactionRecord{Hash: "native-send", AccountID: "a", Chain: "BTC", Direction: "out", FromAddress: "native", ToAddress: "taproot", AmountDisplay: "1 BTC", Status: "pending", CreatedAt: now - 100})
	save(TransactionRecord{Hash: "eth", AccountID: "a", Chain: "ETH", Direction: "out", FromAddress: "eth", Status: "pending", CreatedAt: now - 101})
	// The other format has many more recent transactions.
	for i := range 60 {
		save(TransactionRecord{Hash: fmt.Sprintf("tap-%d", i), AccountID: "a", Chain: "BTC", Direction: "out", FromAddress: "taproot", Status: "confirmed", CreatedAt: now - int64(i)})
	}
	save(TransactionRecord{Hash: "other-wallet", AccountID: "b", Chain: "BTC", Direction: "out", FromAddress: "native", Status: "confirmed", CreatedAt: now})
	old := Deposit{TransactionRecord: TransactionRecord{Hash: "old-aggregate", AccountID: "a", Chain: "BTC", ToAddress: "native", AmountDisplay: "999 BTC", CreatedAt: now}, Asset: "BTC"}
	if _, err := c.SaveDeposits([]Deposit{old}); err != nil {
		t.Fatal(err)
	}
	native := TransactionRecord{Hash: "native-send", AccountID: "a", Chain: "BTC", Direction: "out", FromAddress: "native", ToAddress: "taproot", AmountDisplay: "1.001 BTC", Status: "confirmed", CreatedAt: now - 100}
	taproot := TransactionRecord{Hash: native.Hash, AccountID: "a", Chain: "BTC", Direction: "in", FromAddress: "native", ToAddress: "taproot", AmountDisplay: "1 BTC", Status: "confirmed", CreatedAt: now - 100}
	for _, r := range []struct {
		addr string
		tx   TransactionRecord
	}{{"native", native}, {"taproot", taproot}} {
		if n, e := c.SaveBitcoinActivity("a", r.addr, []TransactionRecord{r.tx}); n != 1 || e != nil {
			t.Fatal(n, e)
		}
		if n, e := c.SaveBitcoinActivity("a", r.addr, []TransactionRecord{r.tx}); n != 0 || e != nil {
			t.Fatal(n, e)
		}
	}
	if _, err := c.SaveBitcoinActivity("a", "native", []TransactionRecord{taproot}); err == nil {
		t.Fatal("incorrect address accepted")
	}
	rows, err := c.ListTransactionsForBitcoinAddress("a", "native", 1, 0)
	if err != nil || len(rows) != 1 || rows[0].Hash != native.Hash || rows[0].AmountDisplay != "1 BTC" || rows[0].Status != "confirmed" {
		t.Fatalf("local confirmation/dedup: %+v %v", rows, err)
	}
	rows, err = c.ListTransactionsForBitcoinAddress("a", "native", 1, 1)
	if err != nil || len(rows) != 1 || rows[0].Hash != "eth" {
		t.Fatal(rows, err)
	}
	rows, err = c.ListTransactionsForBitcoinAddress("a", "native", 1, 2)
	if err != nil || len(rows) != 0 {
		t.Fatal(rows, err)
	}
	rows, err = c.ListTransactionsForBitcoinAddress("a", "taproot", 100, 0)
	if err != nil || len(rows) != 62 {
		t.Fatalf("taproot records %d %v", len(rows), err)
	}
	for _, r := range rows {
		if r.Hash == native.Hash && (r.Direction != "in" || r.ToAddress != "taproot") {
			t.Fatal("recipient transfer direction")
		}
		if r.Hash == "old-aggregate" || r.Hash == "other-wallet" {
			t.Fatal("unscoped record")
		}
	}
	rows, err = c.ListTransactionsForBitcoinAddress("a", "", 100, 0)
	if err != nil || len(rows) != 1 || rows[0].Chain != "ETH" {
		t.Fatal("account without BTC", rows, err)
	}
}
