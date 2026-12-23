package sol

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"dogwallet/internal/infra"

	"github.com/gagliardetto/solana-go"
	"github.com/gagliardetto/solana-go/rpc"
)

type mockNode struct {
	rpc.JSONRPCClient
	program                  solana.PublicKey
	reject                   bool
	wrongCluster, feeChanged bool
	saved                    string
	sent                     int
}

func (m *mockNode) CallForInto(ctx context.Context, out interface{}, method string, params []interface{}) error {
	var result string
	switch method {
	case "getGenesisHash":
		result = `"5eykt4UsFv8P8NJdTREpY1vzqKqZKvdpKuc147dw2N9d"`
		if m.wrongCluster {
			result = `"11111111111111111111111111111111"`
		}
	case "getAccountInfo":
		b := make([]byte, 82)
		b[44], b[45] = 6, 1
		result = fmt.Sprintf(`{"value":{"owner":"%s","data":["%s","base64"]}}`, m.program, base64.StdEncoding.EncodeToString(b))
	case "getLatestBlockhash":
		result = `{"value":{"blockhash":"11111111111111111111111111111111"}}`
	case "getFeeForMessage":
		result = `{"value":5000}`
		if m.feeChanged {
			result = `{"value":6000}`
		}
	case "simulateTransaction":
		tx, e := solana.TransactionFromBase64(params[0].(string))
		if e != nil || len(tx.Signatures) != 1 || tx.Signatures[0] != (solana.Signature{}) {
			return errors.New("invalid unsigned simulation")
		}
		result = `{"value":{"err":null}}`
		if m.reject {
			result = `{"value":{"err":"failure"}}`
		}
	case "sendTransaction":
		m.sent++
		tx, e := solana.TransactionFromBase64(params[0].(string))
		if e != nil || tx.VerifySignatures() != nil || m.saved == "" || m.saved != tx.Signatures[0].String() {
			return errors.New("missing persistence or invalid signature")
		}
		result = fmt.Sprintf("%q", m.saved)
	default:
		return errors.New(method)
	}
	return json.Unmarshal([]byte(result), out)
}
func TestSPLPreviewAndSubmit(t *testing.T) {
	for _, program := range []solana.PublicKey{solana.TokenProgramID, Token2022ProgramID} {
		node := &mockNode{program: program}
		pool := infra.NewRPCPool()
		pool.RegisterEndpoints("sol_mainnet", []string{"mock"})
		svc := NewService(pool)
		svc.client = func(string) *rpc.Client { return rpc.NewWithCustomRPCClient(node) }
		ctx := context.Background()
		payer := solana.NewWallet()
		dest, mint := solana.NewWallet().PublicKey().String(), solana.NewWallet().PublicKey().String()
		prepare := func(d uint8) (*Plan, error) {
			return svc.Prepare(ctx, payer.PublicKey().String(), mint, dest, 12500000, d, 0)
		}
		if _, e := prepare(7); e == nil {
			t.Fatal("accepted wrong decimals")
		}
		node.reject = true
		if _, e := prepare(6); e == nil {
			t.Fatal("accepted failed simulation")
		}
		node.reject = false
		plan, e := prepare(6)
		if e != nil || plan.Fee != 5000 {
			t.Fatal(e)
		}
		ix := plan.tx.Message.Instructions[0]
		if plan.tx.Message.AccountKeys[ix.ProgramIDIndex] != program || ix.Data[0] != 12 {
			t.Fatal("wrong token program")
		}
		for _, wrongCluster := range []bool{true, false} {
			node.wrongCluster, node.feeChanged = wrongCluster, !wrongCluster
			if _, e := svc.Submit(ctx, plan, payer.PrivateKey.String(), func(string) error { t.Fatal("persisted stale preview"); return nil }); e == nil || node.sent != 0 {
				t.Fatal("submitted stale preview")
			}
		}
		node.wrongCluster, node.feeChanged = false, false
		if _, e := svc.Submit(ctx, plan, payer.PrivateKey.String(), func(string) error { return errors.New("disk full") }); e == nil || node.sent != 0 {
			t.Fatal("broadcast without saving")
		}
		hash, e := svc.Submit(ctx, plan, payer.PrivateKey.String(), func(sig string) error { node.saved = sig; return nil })
		if e != nil || hash != node.saved || node.sent != 1 {
			t.Fatal(e, node.sent)
		}
	}
}
