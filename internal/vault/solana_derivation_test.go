package vault

import (
	"encoding/hex"
	"testing"
)

func TestSLIP10Ed25519OfficialVector1(t *testing.T) {
	seed, err := hex.DecodeString("000102030405060708090a0b0c0d0e0f")
	if err != nil {
		t.Fatal(err)
	}
	key, chain := slip10MasterKeyEd25519(seed)
	if hex.EncodeToString(key) != "2b4be7f19ee27bbf30c667b642d5f4aa69fd169872f8fc3059c08ebae2eb19e7" {
		t.Fatalf("master key mismatch: %x", key)
	}
	if hex.EncodeToString(chain) != "90046a93de5380a72b5e45010748567d5ea02bbf6522f979e05c0d8d8ca9fffb" {
		t.Fatalf("master chain code mismatch: %x", chain)
	}

	key, chain, err = slip10CKDEd25519(key, chain, 0x80000000)
	if err != nil {
		t.Fatal(err)
	}
	if hex.EncodeToString(key) != "68e0fe46dfb67e368c75379acec591dad19df3cde26e63b93a8e704f1dade7a3" {
		t.Fatalf("m/0' key mismatch: %x", key)
	}
	if hex.EncodeToString(chain) != "8b59aa11380b624e81507a27fedda59fea6d0b779a778918a2fd3590e16e9c69" {
		t.Fatalf("m/0' chain code mismatch: %x", chain)
	}
}

func TestDeriveSOLFromSeedIsDeterministic(t *testing.T) {
	seed := []byte("dogwallet-slip10-sol-seed-fixture-32b!")
	addr1, priv1, err := deriveSOLFromSeed(seed)
	if err != nil {
		t.Fatalf("first derive: %v", err)
	}
	addr2, priv2, err := deriveSOLFromSeed(seed)
	if err != nil {
		t.Fatalf("second derive: %v", err)
	}
	if addr1 == "" || priv1 == "" {
		t.Fatal("empty SOL address or private key")
	}
	if addr1 != addr2 || priv1 != priv2 {
		t.Fatalf("SOL derivation is not deterministic: %s vs %s", addr1, addr2)
	}
}
