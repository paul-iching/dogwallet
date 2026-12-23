package vault

import (
	"bytes"
	"encoding/hex"
	"testing"
)

func TestSolanaDerivationVector(t *testing.T) {
	seed := make([]byte, 32)
	for i := range seed {
		seed[i] = byte(i)
	}
	const expected = "1867f8ad66f78284dcea741f14b310407c88d7d240ed392d5dd13f6c195bc161"
	key := deriveSolanaPrivateKey(seed)
	if got := hex.EncodeToString(key.Seed()); got != expected {
		t.Fatalf("derived seed = %s, want %s", got, expected)
	}
	if !bytes.Equal(key, deriveSolanaPrivateKey(seed)) {
		t.Fatal("same seed must reproduce the same private key")
	}
	seed[0] ^= 1
	if bytes.Equal(key, deriveSolanaPrivateKey(seed)) {
		t.Fatal("different seed must derive a different private key")
	}
}
