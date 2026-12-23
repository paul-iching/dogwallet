package holdings

import (
	"context"
	"encoding/json"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
)

type stub struct{ calls int }

func (*stub) ChainID(context.Context) (*big.Int, error) { return big.NewInt(8453), nil }
func (s *stub) CallContract(_ context.Context, m ethereum.CallMsg, _ *big.Int) ([]byte, error) {
	s.calls++
	switch common.Bytes2Hex(m.Data[:4]) {
	case "313ce567":
		return common.LeftPadBytes([]byte{18}, 32), nil
	case "70a08231":
		if len(m.Data) == 36 && m.Data[35] == 1 {
			return common.LeftPadBytes(big.NewInt(1000000000000000001).Bytes(), 32), nil
		}
	}
	return nil, nil
}
func TestReadERC(t *testing.T) {
	s := new(stub)
	read := func(id uint64) (string, string, error) {
		s1, a, _, e := ReadERC(context.Background(), s, id, common.HexToAddress("01"), common.HexToAddress("02"))
		return s1, a, e
	}
	if _, _, err := read(1); err == nil || s.calls != 0 {
		t.Fatal("wrong chain")
	}
	if symbol, amount, err := read(8453); err != nil || amount != "1.000000000000000001" || symbol != "ERC-20" {
		t.Fatal(symbol, amount, err)
	}
}
func TestAggregate(t *testing.T) {
	row := json.RawMessage(`{"parsed":{"info":{"mint":"So11111111111111111111111111111111111111112","owner":"wallet","tokenAmount":{"amount":"125","decimals":2}}}}`)
	rows := []json.RawMessage{row, row}
	ts, err := aggregate(rows, "wallet", "SPL")
	if err != nil || len(ts) != 1 || ts[0].Amount != "2.5" {
		t.Fatal(ts, err)
	}
	if _, err = aggregate(rows, "other", "SPL"); err == nil {
		t.Fatal("accepted wrong owner")
	}
	if FormatUnits(big.NewInt(1), 9) != "0.000000001" || FormatUnits(big.NewInt(100), 0) != "100" || FormatUnits(nil, 18) != "0" {
		t.Fatal("precision")
	}
}
