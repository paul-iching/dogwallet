package infra

import (
	"errors"
	"testing"
)

func TestExecutePreparedRetriesPrepareThenReusesPayload(t *testing.T) {
	pool := NewRPCPool()
	pool.RegisterEndpoints("demo", []string{"http://a", "http://b", "http://c"})

	var prepares, actions []string
	prepared := false
	err := pool.ExecutePrepared("demo",
		func(rpcURL string) error {
			prepares = append(prepares, rpcURL)
			if rpcURL == "http://a" {
				return errors.New("prepare fail a")
			}
			prepared = true
			return nil
		},
		func(rpcURL string) error {
			if !prepared {
				t.Fatal("action ran before successful prepare")
			}
			actions = append(actions, rpcURL)
			if rpcURL == "http://b" {
				return errors.New("broadcast fail b")
			}
			return nil
		},
	)
	if err != nil {
		t.Fatalf("ExecutePrepared: %v", err)
	}
	if len(prepares) < 2 || prepares[0] != "http://a" {
		t.Fatalf("expected prepare retry after first URL failure, got %v", prepares)
	}
	if len(actions) != 2 || actions[0] != "http://b" || actions[1] != "http://c" {
		t.Fatalf("expected action retry on same prepared payload, got %v", actions)
	}
	prepareOnC := 0
	for _, u := range prepares {
		if u == "http://c" {
			prepareOnC++
		}
	}
	if prepareOnC != 0 {
		t.Fatalf("prepare should not rerun after success, extra prepares=%v", prepares)
	}
}
