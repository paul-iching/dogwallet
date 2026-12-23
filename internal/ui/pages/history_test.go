package pages

import "testing"

func TestHistoryReplaceAndHide(t *testing.T) {
	tx := HistoryTxItem{
		Chain: "ETH", Direction: "out", Status: TxStatusPending,
		AmountDisplay: "1.0", FeeDisplay: "0.01",
	}
	if !tx.CanReplace() {
		t.Fatal("eth pending out")
	}
	btc := tx
	btc.Chain = "BTC"
	if btc.CanReplace() {
		t.Fatal("btc must not show replace")
	}
	if tx.DisplayAmount(true) != "****" || tx.DisplayFee(true) != "****" {
		t.Fatal("hidden")
	}
	if tx.DisplayAmount(false) != "1.0" {
		t.Fatal("visible")
	}
}

func TestHistoryClearInMemory(t *testing.T) {
	h := NewHistoryView(nil, nil, nil)
	h.Txs = []HistoryTxItem{{Hash: "0x1"}}
	h.Toast = "x"
	h.Modal.PasswordInput = "pw"
	h.ClearInMemory()
	if len(h.Txs) != 0 || h.Toast != "" || h.Modal.PasswordInput != "" {
		t.Fatal("sensitive history state remained")
	}
}
