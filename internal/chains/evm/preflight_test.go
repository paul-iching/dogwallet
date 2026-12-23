package evm

import (
	"context"
	"encoding/json"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"dogwallet/internal/infra"
)

func jsonRPCServer(t *testing.T, handle func(method string, params json.RawMessage) (any, error)) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		write := func(id json.RawMessage, result any, rpcErr error) {
			resp := map[string]any{"jsonrpc": "2.0", "id": id}
			if rpcErr != nil {
				resp["error"] = map[string]any{"code": -32000, "message": rpcErr.Error()}
			} else {
				resp["result"] = result
			}
			_ = json.NewEncoder(w).Encode(resp)
		}
		if len(body) > 0 && body[0] == '[' {
			var batch []struct {
				Method string          `json:"method"`
				Params json.RawMessage `json:"params"`
				ID     json.RawMessage `json:"id"`
			}
			if err := json.Unmarshal(body, &batch); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			out := make([]map[string]any, 0, len(batch))
			for _, item := range batch {
				res, callErr := handle(item.Method, item.Params)
				entry := map[string]any{"jsonrpc": "2.0", "id": item.ID}
				if callErr != nil {
					entry["error"] = map[string]any{"code": -32000, "message": callErr.Error()}
				} else {
					entry["result"] = res
				}
				out = append(out, entry)
			}
			_ = json.NewEncoder(w).Encode(out)
			return
		}
		var req struct {
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
			ID     json.RawMessage `json:"id"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		res, callErr := handle(req.Method, req.Params)
		write(req.ID, res, callErr)
	}))
}

func TestPreflightCallChecksChainIDCallGasAndBalance(t *testing.T) {
	from := "0x70997970C51812dc3A010C7d01b50e0d17dc79C8"
	to := "0x3C44CdDdB6a900fa2b585dd299e03d12FA4293BC"
	srv := jsonRPCServer(t, func(method string, _ json.RawMessage) (any, error) {
		switch method {
		case "eth_chainId":
			return "0x1", nil
		case "eth_getTransactionCount":
			return "0x4", nil
		case "eth_getBalance":
			return "0x56BC75E2D63100000", nil // 100 ETH
		case "eth_call":
			return "0x", nil
		case "eth_estimateGas":
			return "0x5208", nil // 21000
		default:
			return nil, errRPC(method)
		}
	})
	t.Cleanup(srv.Close)

	pool := infra.NewRPCPool()
	pool.RegisterEndpoints("evm_1", []string{srv.URL})
	svc := NewService(pool, nil)
	got, err := svc.PreflightCall(context.Background(), 1, from, to, big.NewInt(1e18), nil, big.NewInt(1.5e9), big.NewInt(25e9))
	if err != nil {
		t.Fatal(err)
	}
	if got.ChainID != 1 || got.Nonce != 4 || got.GasLimit < 21000 {
		t.Fatalf("got %+v", got)
	}
	if strings.Contains(got.Summary, "本地草稿") {
		t.Fatalf("summary still draft: %s", got.Summary)
	}
}

func TestPreflightCallRejectsChainIDMismatchAndLowBalance(t *testing.T) {
	from := "0x70997970C51812dc3A010C7d01b50e0d17dc79C8"
	to := "0x3C44CdDdB6a900fa2b585dd299e03d12FA4293BC"
	srv := jsonRPCServer(t, func(method string, _ json.RawMessage) (any, error) {
		switch method {
		case "eth_chainId":
			return "0x38", nil
		default:
			return "0x0", nil
		}
	})
	t.Cleanup(srv.Close)
	pool := infra.NewRPCPool()
	pool.RegisterEndpoints("evm_1", []string{srv.URL})
	svc := NewService(pool, nil)
	if _, err := svc.PreflightCall(context.Background(), 1, from, to, big.NewInt(1), nil, big.NewInt(1), big.NewInt(1)); err == nil {
		t.Fatal("expected chain id mismatch")
	}

	srv2 := jsonRPCServer(t, func(method string, _ json.RawMessage) (any, error) {
		switch method {
		case "eth_chainId":
			return "0x1", nil
		case "eth_getTransactionCount":
			return "0x1", nil
		case "eth_getBalance":
			return "0x1", nil
		case "eth_call":
			return "0x", nil
		case "eth_estimateGas":
			return "0x5208", nil
		default:
			return nil, errRPC(method)
		}
	})
	t.Cleanup(srv2.Close)
	pool2 := infra.NewRPCPool()
	pool2.RegisterEndpoints("evm_1", []string{srv2.URL})
	svc2 := NewService(pool2, nil)
	if _, err := svc2.PreflightCall(context.Background(), 1, from, to, new(big.Int).SetUint64(1e18), nil, big.NewInt(1.5e9), big.NewInt(25e9)); err == nil {
		t.Fatal("expected insufficient balance")
	}
}

type rpcMethodError string

func (e rpcMethodError) Error() string { return "unhandled " + string(e) }

func errRPC(method string) error { return rpcMethodError(method) }
