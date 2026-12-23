package vault

import (
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/sha512"
	"encoding/binary"
)

// SLIP-0010 Ed25519, m/44'/501'/0'/0'. Every child is hardened.
func deriveSolanaPrivateKey(seed []byte) ed25519.PrivateKey {
	mac := hmac.New(sha512.New, []byte("ed25519 seed"))
	mac.Write(seed)
	key := mac.Sum(nil)
	for _, index := range []uint32{44, 501, 0, 0} {
		var input [37]byte
		copy(input[1:33], key[:32])
		binary.BigEndian.PutUint32(input[33:], index|0x80000000)
		mac = hmac.New(sha512.New, key[32:])
		mac.Write(input[:])
		clear(key)
		key = mac.Sum(nil)
		clear(input[:])
	}
	defer clear(key)
	return ed25519.NewKeyFromSeed(key[:32])
}
