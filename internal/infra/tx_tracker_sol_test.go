package infra

import (
	"testing"

	solanarpc "github.com/gagliardetto/solana-go/rpc"
)

func TestInterpretSOLSignatureStatus(t *testing.T) {
	now := int64(1_000)
	status, _, done := interpretSOLSignatureStatus(nil, now-10, now)
	if done {
		t.Fatalf("recent missing status should stay pending, got %s", status)
	}

	status, _, done = interpretSOLSignatureStatus(nil, now-120, now)
	if !done || status != StatusFailed {
		t.Fatalf("expired missing status should fail, got %s done=%v", status, done)
	}

	failed := &solanarpc.SignatureStatusesResult{Err: map[string]any{"InstructionError": 1}, Slot: 9}
	status, _, done = interpretSOLSignatureStatus(failed, now-1, now)
	if !done || status != StatusFailed {
		t.Fatalf("on-chain err should fail, got %s done=%v", status, done)
	}

	ok := &solanarpc.SignatureStatusesResult{Slot: 42, ConfirmationStatus: solanarpc.ConfirmationStatusFinalized}
	status, msg, done := interpretSOLSignatureStatus(ok, now-1, now)
	if !done || status != StatusConfirmed {
		t.Fatalf("finalized should confirm, got %s done=%v", status, done)
	}
	if msg == "" {
		t.Fatal("expected confirmation message")
	}

	confirmedOnly := &solanarpc.SignatureStatusesResult{Slot: 41, ConfirmationStatus: solanarpc.ConfirmationStatusConfirmed}
	status, _, done = interpretSOLSignatureStatus(confirmedOnly, now-1, now)
	if done {
		t.Fatalf("confirmed-but-not-finalized should stay pending, got %s", status)
	}
}
