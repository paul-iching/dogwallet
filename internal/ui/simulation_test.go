package ui

import (
	"bytes"
	"context"
	"errors"
	"math/big"
	"strings"
	"testing"
	"time"

	"dogwallet/internal/holdings"
	"dogwallet/internal/model"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

type mockEVM struct {
	reject  bool
	balance int64
}

func (mockEVM) ChainID(context.Context) (*big.Int, error)                        { return big.NewInt(1), nil }
func (mockEVM) CodeAt(context.Context, common.Address, *big.Int) ([]byte, error) { return nil, nil }
func (m mockEVM) CallContract(_ context.Context, msg ethereum.CallMsg, _ *big.Int) ([]byte, error) {
	if len(msg.Data) < 4 {
		return nil, nil
	}
	result := int64(0)
	switch common.Bytes2Hex(msg.Data[:4]) {
	case "313ce567":
		result = 6
	case "70a08231":
		result = 12500000
	case "95d89b41":
		return nil, errors.New("no metadata")
	case "a9059cbb":
		if !m.reject {
			result = 1
		}
	default:
		return nil, errors.New("unexpected calldata")
	}
	return common.LeftPadBytes(big.NewInt(result).Bytes(), 32), nil
}
func (mockEVM) EstimateGas(context.Context, ethereum.CallMsg) (uint64, error) { return 50000, nil }
func (mockEVM) SuggestGasTipCap(context.Context) (*big.Int, error)            { return big.NewInt(1), nil }
func (mockEVM) HeaderByNumber(context.Context, *big.Int) (*types.Header, error) {
	return &types.Header{BaseFee: big.NewInt(2)}, nil
}
func (m mockEVM) BalanceAt(context.Context, common.Address, *big.Int) (*big.Int, error) {
	return big.NewInt(m.balance), nil
}
func TestTokenSimulation(t *testing.T) {
	a := testWallet()
	a.Page = "assets"
	token := holdings.Token{Network: "evm_1", Contract: "0x" + strings.Repeat("11", 20), Symbol: "DEMO", Decimals: 6}
	a.startTokenSend(token)
	if a.Page != "send" || a.SendState.TokenContract != token.Contract || a.SendState.TokenDecimals != 6 {
		t.Fatal("wrong asset")
	}
	r := &review{account: a.ActiveAccount.ID, chain: "ETH", chainID: 1, contract: token.Contract, decimals: 6, address: "0x" + strings.Repeat("22", 20)}
	if raw, e := parseUnits("12.5", "ETH", 6); e != nil || raw != "12500000" {
		t.Fatal(raw, e)
	}
	if _, e := parseUnits("12.5000001", "ETH", 6); e == nil {
		t.Fatal("excess decimals")
	}
	preview := func(m mockEVM, n int64) (*simulation, error) {
		return checkEVM(context.Background(), m, r, a.ActiveAccount.Addresses.ETH, big.NewInt(n))
	}
	ok := mockEVM{false, 1000000}
	q, e := preview(ok, 12500000)
	if e != nil || q.gas != 57500 || len(q.data) != 68 || !bytes.Equal(q.data[16:36], common.HexToAddress(r.address).Bytes()) || new(big.Int).SetBytes(q.data[36:]).Int64() != 12500000 {
		t.Fatal(q, e)
	}
	if _, e := preview(mockEVM{true, 1000000}, 1); e == nil {
		t.Fatal("false transfer result")
	}
	if _, e := preview(mockEVM{}, 1); e == nil {
		t.Fatal("no gas")
	}
	if _, e := preview(ok, 12500001); e == nil {
		t.Fatal("insufficient tokens")
	}
	r.decimals = 9
	if _, e := preview(ok, 1); e == nil {
		t.Fatal("changed decimals")
	}
	a.SendState.review = r
	q.expires = time.Now().Add(-time.Second)
	a.SendState.quote = q
	a.SendState.PasswordInput = "test"
	a.executeSendAsync(nil, a.ActiveAccount)
	if a.SendState.Submitting || a.SendState.PasswordInput != "" || a.SendState.ErrorMsg == "" {
		t.Fatal("expired simulation not blocked")
	}
	a.Page = "assets"
	a.ActiveAccount.Type = model.AccountWatchOnly
	a.startTokenSend(token)
	if a.Page == "send" {
		t.Fatal("watch-only")
	}
}
