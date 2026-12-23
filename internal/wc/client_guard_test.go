package wc

import "testing"

func TestNewClientRejectsDefaultProjectID(t *testing.T) {
	_, err := NewClientWithRelay("dogwallet-default-project-id", "wss://relay.walletconnect.com", nil, nil)
	if err == nil {
		t.Fatal("placeholder project id should be rejected")
	}
}

func TestNewClientRejectsCredentialedRelay(t *testing.T) {
	_, err := NewClientWithRelay("real-project-id", "wss://user:pass@relay.walletconnect.com", nil, nil)
	if err == nil {
		t.Fatal("relay with userinfo should be rejected")
	}
}

func TestOriginRejectsUserinfoAndHTTP(t *testing.T) {
	if Origin("https://user:pass@dapp.example") != "" {
		t.Fatal("userinfo origin must be empty")
	}
	if Origin("http://dapp.example") != "" {
		t.Fatal("http origin must be empty")
	}
	if Origin("https://dapp.example/path") != "https://dapp.example" {
		t.Fatalf("got %q", Origin("https://dapp.example/path"))
	}
}
