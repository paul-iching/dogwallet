package wc

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestReviewBindsMessageToSession(t *testing.T) {
	owner := "0x" + strings.Repeat("1", 40)
	meta := &SessionMeta{PeerURL: "https://example.org/app", Expiry: time.Now().Unix() + 300, ApprovedAccts: []string{"eip155:1:" + owner}}
	c := Client{sessions: map[string]*SessionMeta{"active": meta}}
	req := SignRequestEvent{SessionTopic: "active", ChainID: 1, Method: "personal_sign"}
	req.RawParams, _ = json.Marshal([]string{"0x68656c6c6f", owner})
	origin, msg, err := c.Review(req, owner)
	if err != nil || origin != "https://example.org" || msg != "hello" {
		t.Fatal(origin, msg, err)
	}
	reject := func(r SignRequestEvent) {
		t.Helper()
		if _, _, err := c.Review(r, owner); err == nil {
			t.Error("expected rejection", r.Method)
		}
	}
	for _, bad := range []string{"0x0g", "0x", "0xff", "\u202ehello", "\x00"} {
		r := req
		r.RawParams, _ = json.Marshal([]string{bad, owner})
		reject(r)
	}
	wrong := req
	wrong.ChainID = 8453
	reject(wrong)
	wrong = req
	wrong.RawParams, _ = json.Marshal([]string{"hello", "0x" + strings.Repeat("2", 40)})
	reject(wrong)
	wrong = req
	wrong.Method = "eth_sendTransaction"
	reject(wrong)
	wrong = req
	wrong.SessionTopic = "other"
	reject(wrong)
	wrong = req
	wrong.ExpiresAt = time.Now().Add(-time.Second)
	reject(wrong)
	meta.Expiry = 1
	reject(req)
	if Origin("https://trusted.example@other.example") != "" || chainNumber("solana:1") != 0 || chainNumber("eip155:1") != 1 {
		t.Fatal("invalid origin or network")
	}
}

func TestPlaceholderDisablesPairing(t *testing.T) {
	if client, err := NewClient("dogwallet-default-project-id", nil, nil); client != nil || err == nil {
		t.Fatal("placeholder must not connect")
	}
}

func TestSecureRelayAndEnvelopes(t *testing.T) {
	for _, relay := range []string{"ws://example.com", "wss://user@example.com", "wss://example.com?auth=oops"} {
		if _, e := NewClientWithRelay("test", relay, nil, nil); e == nil {
			t.Fatal("accepted unsafe relay")
		}
	}
	c, err := NewClient("test", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	topic := strings.Repeat("a", 64)
	c.topicKeys[topic] = []byte{42}
	if c.Pair("wc:"+topic+"@2?symKey="+strings.Repeat("b", 64)) == nil || c.topicKeys[topic][0] != 42 {
		t.Fatal("overwrote active pairing")
	}
	for _, version := range []byte{1, 2} {
		data := make([]byte, 32)
		data[0] = version
		if _, e := decryptEnvelope(make([]byte, 32), base64.StdEncoding.EncodeToString(data)); e == nil {
			t.Fatal("accepted invalid envelope")
		}
	}
}
