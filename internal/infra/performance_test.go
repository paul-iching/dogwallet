package infra

import (
	"testing"
	"time"
)

func TestDepositsAndMarks(t *testing.T) {
	c, e := NewCacheDB(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	now := time.Now().Unix()
	tx := TransactionRecord{AccountID: "sender", Chain: "ETH", ChainID: 1, Hash: "abc", Direction: "out", Status: "pending", CreatedAt: now}
	if e = c.UpsertTransaction(tx); e != nil {
		t.Fatal(e)
	}
	tx.AccountID = "receiver"
	a := Deposit{tx, "native"}
	b := Deposit{tx, "log:1"}
	if n, e := c.SaveDeposits([]Deposit{a, b, a}); n != 2 || e != nil {
		t.Fatal(n, e)
	}
	if n, e := c.SaveDeposits([]Deposit{a, b}); n != 0 || e != nil {
		t.Fatal(n, e)
	}
	for _, tc := range []struct {
		id, dir string
		size    int
	}{{"sender", "out", 1}, {"receiver", "in", 2}, {"other", "", 0}} {
		list, e := c.ListTransactionsByAccount(tc.id, 50, 0)
		if e != nil || len(list) != tc.size {
			t.Fatal(list, e)
		}
		for _, r := range list {
			if r.Direction != tc.dir || r.AccountID != tc.id || tc.dir == "in" && r.Status != "confirmed" {
				t.Fatal(r)
			}
		}
	}
	for i, h := range []Holding{{1, 100}, {3, 100}, {3, 110}, {1, 110}, {1, 105}} {
		if e = c.SaveMark("a", Mark{Time: now - int64(4-i)*300, Items: map[string]Holding{"BTC": h, "SOL": {2, 10}}}); e != nil {
			t.Fatal(e)
		}
	}
	ms, e := c.Marks("a", 1)
	if e != nil || len(ms) != 5 {
		t.Fatal(ms, e)
	}
	pts := Performance(ms, "")
	if pts[1].Gain != 0 || pts[2].Gain != 30 || pts[3].Gain != 30 || pts[4].Gain != 25 || pts[4].Value != 125 {
		t.Fatal(pts)
	}
	if Performance(ms, "BTC")[4].Value != 105 {
		t.Fatal("network filter")
	}
	if m, e := c.Marks("b", 1); e != nil || len(m) != 0 {
		t.Fatal("account isolation")
	}
}
