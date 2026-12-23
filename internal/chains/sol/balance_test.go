package sol

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"dogwallet/internal/infra"
)

func solJSONRPCServer(t *testing.T, handle func(method string, params json.RawMessage) (any, error)) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req struct {
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
			ID     json.RawMessage `json:"id"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		res, err := handle(req.Method, req.Params)
		resp := map[string]any{"jsonrpc": "2.0", "id": req.ID}
		if err != nil {
			resp["error"] = map[string]any{"code": -32000, "message": err.Error()}
		} else {
			resp["result"] = res
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
}

func TestLamportsToSOL(t *testing.T) {
	if got := LamportsToSOL(1_000_000_000); got != 1 {
		t.Fatalf("got %v", got)
	}
	if got := LamportsToSOL(0); got != 0 {
		t.Fatalf("got %v", got)
	}
}

func TestGetNativeBalance(t *testing.T) {
	const addr = "9xQeWvG816bUx9EPjHmaT23yvVM2ZWbrrpZb9PusVFin"
	srv := solJSONRPCServer(t, func(method string, _ json.RawMessage) (any, error) {
		if method != "getBalance" {
			t.Fatalf("method=%s", method)
		}
		return map[string]any{
			"context": map[string]any{"slot": 1},
			"value":   2_500_000_000,
		}, nil
	})
	t.Cleanup(srv.Close)
	pool := infra.NewRPCPool()
	pool.RegisterEndpoints("sol_mainnet", []string{srv.URL})
	svc := NewService(pool)
	got, err := svc.GetNativeBalance(context.Background(), addr)
	if err != nil {
		t.Fatal(err)
	}
	if got != 2_500_000_000 {
		t.Fatalf("lamports=%d", got)
	}
}
