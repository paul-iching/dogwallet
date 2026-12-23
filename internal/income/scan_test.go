package income

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestBTCReceipts(t *testing.T) {
	h := strings.Repeat("1", 64)
	sample := fmt.Sprintf(`[{"txid":"%s","status":{"confirmed":true,"block_time":1},"vin":[{"prevout":{"scriptpubkey_address":"other"}}],"vout":[{"scriptpubkey_address":"me","value":1},{"scriptpubkey_address":"me","value":2}]}]`, h)
	rows, e := bitcoin(strings.NewReader(sample), "me")
	if e != nil || len(rows) != 1 || rows[0].Amount != "0.00000003 BTC" {
		t.Fatal(rows, e)
	}
	for _, s := range []string{strings.ReplaceAll(sample, "other", "me"), strings.ReplaceAll(sample, "true", "false")} {
		rows, e := bitcoin(strings.NewReader(s), "me")
		if e != nil || len(rows) != 0 {
			t.Fatal(rows, e)
		}
	}
}
func TestSolDelta(t *testing.T) {
	var tx solTx
	e := json.Unmarshal([]byte(`{"blockTime":10,"transaction":{"signatures":["sig"],"message":{"accountKeys":[{"pubkey":"me"}]}},"meta":{"preBalances":[1],"postBalances":[9],"preTokenBalances":[{"owner":"me","mint":"So11111111111111111111111111111111111111112","uiTokenAmount":{"amount":"100","decimals":2}}],"postTokenBalances":[{"owner":"me","mint":"So11111111111111111111111111111111111111112","uiTokenAmount":{"amount":"125","decimals":2}}]}}`), &tx)
	if e != nil {
		t.Fatal(e)
	}
	rows, e := solDelta(tx, "me", "sig")
	if e != nil || len(rows) != 2 || rows[0].Amount != "0.000000008 SOL" || !strings.HasPrefix(rows[1].Amount, "0.25 SPL") {
		t.Fatal(rows, e)
	}
	tx.Meta.Err = "failed"
	if rows, _ := solDelta(tx, "me", "sig"); len(rows) != 0 {
		t.Fatal("failed tx")
	}
}

type mockRPC struct{ success bool }

func (m mockRPC) CallContext(ctx context.Context, dst any, method string, args ...any) error {
	hash := "0x" + strings.Repeat("1", 64)
	var data string
	switch method {
	case "eth_chainId":
		data = `"0x1"`
	case "eth_getBalance":
		data = `"0x0"`
		if args[1] == "0x4" {
			data = `"0x1"`
		}
	case "eth_getBlockByNumber":
		data = `{"number":"0x4"}`
		if args[1] == true {
			data = fmt.Sprintf(`{"number":"0x4","timestamp":"0x10","transactions":[{"from":"0x0000000000000000000000000000000000000001","to":"0x0000000000000000000000000000000000000002","value":"0x1","hash":"%s"}]}`, hash)
		}
	case "eth_getTransactionReceipt":
		status := 0
		if m.success {
			status = 1
		}
		data = fmt.Sprintf(`{"transactionHash":"%s","status":"0x%d"}`, hash, status)
	default:
		return errors.New(method)
	}
	return json.Unmarshal([]byte(data), dst)
}
func TestEVMReceipts(t *testing.T) {
	n := Network{Address: "0x0000000000000000000000000000000000000002", ID: 1, Decimals: 18, Symbol: "ETH"}
	for _, ok := range []bool{true, false} {
		r, h, e := evmReceipts(context.Background(), mockRPC{ok}, n, 0)
		if e != nil || h != 4 || (len(r) == 1) != ok {
			t.Fatal(r, h, e)
		}
		if ok && r[0].Amount != "0.000000000000000001 ETH" {
			t.Fatal(r)
		}
	}
	n.ID = 2
	if _, _, e := evmReceipts(context.Background(), mockRPC{}, n, 0); e == nil {
		t.Fatal("wrong chain")
	}
}

func TestBitcoinAcrossFormats(t *testing.T) {
	data := `[{"txid":"` + strings.Repeat("01", 32) + `","vin":[{"prevout":{"scriptpubkey_address":"outside"}}],"vout":[{"scriptpubkey_address":"one","value":1000},{"scriptpubkey_address":"two","value":2000}],"status":{"confirmed":true,"block_time":1}}]`
	rows, err := bitcoin(strings.NewReader(data), "one", "two")
	if err != nil || len(rows) != 1 || rows[0].Amount != "0.00003 BTC" {
		t.Fatalf("split payment %v %v", rows, err)
	}
	rows, err = bitcoin(strings.NewReader(strings.Replace(data, "outside", "two", 1)), "one", "two")
	if err != nil || len(rows) != 0 {
		t.Fatal("own output treated as income")
	}
}
