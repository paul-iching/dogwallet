package evm

import (
	"context"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"dogwallet/internal/infra"

	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/ethereum/go-ethereum/rpc"
)

type nodeTransport http.HandlerFunc

func (serve nodeTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	defer req.Body.Close()
	w := httptest.NewRecorder()
	serve(w, req)
	return w.Result(), nil
}

func TestBroadcastRetryReusesSignedTransaction(t *testing.T) {
	var mu sync.Mutex
	var raw []string
	var nonceCalls, persistCalls int
	makeNode := func(fail bool) nodeTransport {
		return func(w http.ResponseWriter, r *http.Request) {
			var req struct {
				ID     json.RawMessage
				Method string
				Params []json.RawMessage
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
				return
			}
			mu.Lock()
			defer mu.Unlock()
			var result any
			switch req.Method {
			case "eth_chainId":
				result = "0x1"
			case "eth_getTransactionCount":
				nonceCalls++
				result = "0x7"
			case "eth_estimateGas":
				result = "0x5208"
			case "eth_sendRawTransaction":
				if persistCalls != 1 {
					t.Error("broadcast attempted before persistence")
				}
				raw = append(raw, string(req.Params[0]))
				if fail {
					http.Error(w, "timeout", http.StatusGatewayTimeout)
					return
				}
				result = "0x0000000000000000000000000000000000000000000000000000000000000000"
			default:
				t.Errorf("unexpected method %s", req.Method)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
		}
	}
	first, second := makeNode(true), makeNode(false)

	pool := infra.NewRPCPool()
	pool.RegisterEndpoints("evm_1", []string{"https://first.invalid", "https://second.invalid"})
	svc := NewService(pool, nil)
	svc.dial = func(ctx context.Context, url string) (*ethclient.Client, error) {
		transport := first
		if url == "https://second.invalid" {
			transport = second
		}
		client, err := rpc.DialOptions(ctx, url, rpc.WithHTTPClient(&http.Client{Transport: transport}))
		if err != nil {
			return nil, err
		}
		return ethclient.NewClient(client), nil
	}
	hash, err := svc.SignAndSendETH(context.Background(), 1, "0000000000000000000000000000000000000000000000000000000000000001", "0x0000000000000000000000000000000000000002", big.NewInt(1), big.NewInt(1), big.NewInt(2), nil, func(hash string, nonce, gas uint64) error {
		mu.Lock()
		defer mu.Unlock()
		persistCalls++
		if nonce != 7 {
			t.Errorf("nonce=%d", nonce)
		}
		return nil
	})
	if err != nil || hash == "" {
		t.Fatalf("send: %s %v", hash, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(raw) != 2 || raw[0] != raw[1] || nonceCalls != 1 || persistCalls != 1 {
		t.Fatalf("retry signed again: sends=%d nonce calls=%d persistence calls=%d", len(raw), nonceCalls, persistCalls)
	}
}
