package income

import (
	"strings"
	"testing"
)

func TestBitcoinActivityNetByAddress(t *testing.T) {
	id := strings.Repeat("ab", 32)
	data := `[{"txid":"` + id + `","vin":[{"prevout":{"scriptpubkey_address":"native","value":100000}}],"vout":[{"scriptpubkey_address":"taproot","value":20000},{"scriptpubkey_address":"native","value":79000}],"status":{"confirmed":true,"block_time":123}}]`
	for _, test := range []struct{ addr, dir, amount string }{{"native", "out", "0.00021 BTC"}, {"taproot", "in", "0.0002 BTC"}} {
		rows, err := decodeBitcoinActivity(strings.NewReader(data), "a", test.addr)
		if err != nil || len(rows) != 1 || rows[0].Direction != test.dir || rows[0].AmountDisplay != test.amount {
			t.Fatalf("%s: %+v %v", test.addr, rows, err)
		}
	}
	rows, err := decodeBitcoinActivity(strings.NewReader(data), "a", "legacy")
	if err != nil || len(rows) != 0 {
		t.Fatal("unrelated address", rows, err)
	}
	for _, bad := range []string{data + "[]", "null", strings.Replace(data, "79000", "-1", 1), strings.Replace(data, `"value":100000`, `"value":null`, 1)} {
		if _, err := decodeBitcoinActivity(strings.NewReader(bad), "a", "native"); err == nil {
			t.Fatal("accepted invalid activity")
		}
	}
}
