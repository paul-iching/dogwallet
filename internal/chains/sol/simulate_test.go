package sol

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"dogwallet/internal/infra"
)

func TestSimulateUnsignedNativeRejectsZero(t *testing.T) {
	svc := NewService(infra.NewRPCPool())
	if _, err := svc.SimulateUnsignedNative(context.Background(), "9xQeWvG816bUx9EPjHmaT23yvVM2ZWbrrpZb9PusVFin", "9xQeWvG816bUx9EPjHmaT23yvVM2ZWbrrpZb9PusVFin", 0); err == nil {
		t.Fatal("zero lamports")
	}
}

func TestSimulateUnsignedNativeUsesUnsignedSim(t *testing.T) {
	from := "9xQeWvG816bUx9EPjHmaT23yvVM2ZWbrrpZb9PusVFin"
	to := "EPjFWdd5AufqSSqeM2qN1xzybapC8G4wEGGkZwyTDt1v"
	var sawSimulate bool
	srv := solJSONRPCServer(t, func(method string, params json.RawMessage) (any, error) {
		switch method {
		case "getGenesisHash":
			return MainnetGenesisHash, nil
		case "getLatestBlockhash":
			return map[string]any{
				"context": map[string]any{"slot": 10},
				"value": map[string]any{
					"blockhash":            "EkSnNWid2cvwEVnVx9aBqawnngCBkTqUej9KfZcJrv8w",
					"lastValidBlockHeight": 100,
				},
			}, nil
		case "simulateTransaction":
			sawSimulate = true
			var p []json.RawMessage
			if err := json.Unmarshal(params, &p); err != nil || len(p) < 2 {
				return nil, err
			}
			var opts map[string]any
			if err := json.Unmarshal(p[1], &opts); err != nil {
				return nil, err
			}
			if opts["sigVerify"] == true {
				return nil, errors.New("unsigned simulate must not set sigVerify")
			}
			return map[string]any{
				"context": map[string]any{"slot": 10},
				"value": map[string]any{
					"err":           nil,
					"unitsConsumed": 1500,
					"logs":          []string{"ok"},
				},
			}, nil
		default:
			return nil, errors.New("unexpected " + method)
		}
	})
	t.Cleanup(srv.Close)
	pool := infra.NewRPCPool()
	pool.RegisterEndpoints("sol_mainnet", []string{srv.URL})
	svc := NewService(pool)
	got, err := svc.SimulateUnsignedNative(context.Background(), from, to, 1_000_000)
	if err != nil {
		t.Fatal(err)
	}
	if !sawSimulate {
		t.Fatal("expected simulateTransaction")
	}
	if got.UnitsConsumed != 1500 {
		t.Fatalf("got %+v", got)
	}
}

func TestSimulateUnsignedNativeRejectsWrongGenesis(t *testing.T) {
	from := "9xQeWvG816bUx9EPjHmaT23yvVM2ZWbrrpZb9PusVFin"
	to := "EPjFWdd5AufqSSqeM2qN1xzybapC8G4wEGGkZwyTDt1v"
	srv := solJSONRPCServer(t, func(method string, _ json.RawMessage) (any, error) {
		if method == "getGenesisHash" {
			return "11111111111111111111111111111111", nil
		}
		return nil, errors.New(method)
	})
	t.Cleanup(srv.Close)
	pool := infra.NewRPCPool()
	pool.RegisterEndpoints("sol_mainnet", []string{srv.URL})
	svc := NewService(pool)
	if _, err := svc.SimulateUnsignedNative(context.Background(), from, to, 1); err == nil {
		t.Fatal("expected genesis mismatch")
	}
}
