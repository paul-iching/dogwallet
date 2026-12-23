package pages

import (
	"strings"
	"testing"

	"dogwallet/internal/infra"
	"dogwallet/internal/model"

	native "github.com/egoist/mygo/ui"
)

func TestExplorerAndFilter(t *testing.T) {
	tx := HistoryTxItem{Chain: "ETH", ChainID: 8453, Hash: "0x" + strings.Repeat("ab", 32), Direction: "in", Status: TxStatusConfirmed, FromAddress: "0x123"}
	if tx.explorer() != "https://basescan.org/tx/"+tx.Hash || !tx.matches("BASE", "confirmed") || tx.matches("123", "failed") || !tx.matches("123", "") {
		t.Fatal("filter or link")
	}
	tx.ChainID = 12345
	if tx.explorer() != "" {
		t.Fatal("unknown network")
	}
	tx.Chain = "BTC"
	tx.Hash = strings.Repeat("ab", 32)
	if tx.explorer() != "https://mempool.space/tx/"+tx.Hash {
		t.Fatal("BTC link")
	}
	tx.Hash = "../foo"
	if tx.explorer() != "" {
		t.Fatal("invalid hash")
	}
	tx.Chain = "SOL"
	tx.Hash = strings.Repeat("1", 64)
	if tx.explorer() != "https://solscan.io/tx/"+tx.Hash {
		t.Fatal("SOL link")
	}
}

func TestTransactionNote(t *testing.T) {
	db, err := infra.NewCacheDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tx := HistoryTxItem{Chain: "BTC", ToAddress: "test-btc", Hash: strings.Repeat("a", 64), AmountDisplay: "0.25 BTC", Direction: "in", Status: TxStatusConfirmed}
	h := new(HistoryView)
	h.SetTransactions([]HistoryTxItem{tx})
	acc := model.AccountMeta{ID: "wallet-a", Addresses: model.AccountAddresses{BTC: "test-btc"}}
	tt := native.NewTester(func(ctx *native.Context) { h.Render(ctx, db, acc, false, "", "全部网络", func() {}, nil) }, 460, 1100)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("%v %v", err, tt.Texts())
		}
		tt.Frame()
	}
	click("0.25 BTC")
	h.note = "  停车费  "
	click("保存备注")
	h.Focus(tx, db, "wallet-b")
	if h.note != "" {
		t.Fatal("note visible to another account")
	}
	h.Focus(tx, db, acc.ID)
	if h.note != "停车费" {
		t.Fatal("note not restored", h.note)
	}
	h.note = strings.Repeat("长", 121)
	click("保存备注")
	if h.noteStatus != "最多 120 个字符" {
		t.Fatal("missing length validation", h.noteStatus)
	}
	h.note = ""
	click("保存备注")
	h.Focus(tx, db, acc.ID)
	if h.note != "" {
		t.Fatal("note not cleared")
	}
}
