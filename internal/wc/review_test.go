package wc

import (
	"testing"
	"time"
)

func TestReviewSignRequestRequiresHTTPSAndWindow(t *testing.T) {
	now := time.Now()
	ev := SignRequestEvent{
		PeerURL:    "https://dapp.example",
		ChainID:    1,
		Summary:    "personal_sign hello",
		ReceivedAt: now,
	}
	if err := ReviewSignRequest(ev, "0xabc", now); err != nil {
		t.Fatal(err)
	}
	ev.PeerURL = "http://dapp.example"
	if err := ReviewSignRequest(ev, "0xabc", now); err == nil {
		t.Fatal("http origin should be rejected")
	}
	ev.PeerURL = "https://dapp.example"
	if err := ReviewSignRequest(ev, "0xabc", now.Add(3*time.Minute)); err == nil {
		t.Fatal("expired request should be rejected")
	}
}

func TestContainsUnsafeJSONNumber(t *testing.T) {
	if containsUnsafeJSONNumber([]byte(`{"n":123}`)) {
		t.Fatal("small ints are safe")
	}
	if !containsUnsafeJSONNumber([]byte(`{"n":1.23456789012345678901e+30}`)) {
		t.Fatal("high-precision numbers should be rejected")
	}
}
