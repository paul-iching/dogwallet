package vault

import (
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/sha512"
	"encoding/binary"
	"errors"
	"fmt"

	"github.com/gagliardetto/solana-go"
)

const slip10HardenedOffset uint32 = 0x80000000

var solanaDefaultPath = []uint32{
	slip10HardenedOffset + 44,
	slip10HardenedOffset + 501,
	slip10HardenedOffset + 0,
	slip10HardenedOffset + 0,
}

func slip10MasterKeyEd25519(seed []byte) (key, chainCode []byte) {
	mac := hmac.New(sha512.New, []byte("ed25519 seed"))
	mac.Write(seed)
	i := mac.Sum(nil)
	return i[:32], i[32:]
}

func slip10CKDEd25519(parentKey, parentChain []byte, index uint32) (key, chainCode []byte, err error) {
	if index < slip10HardenedOffset {
		return nil, nil, errors.New("SLIP-0010 Ed25519 仅支持硬化派生")
	}
	data := make([]byte, 1+32+4)
	copy(data[1:33], parentKey)
	binary.BigEndian.PutUint32(data[33:], index)
	mac := hmac.New(sha512.New, parentChain)
	mac.Write(data)
	clear(data)
	i := mac.Sum(nil)
	return i[:32], i[32:], nil
}

func deriveEd25519Key(seed []byte, path []uint32) ([]byte, error) {
	key, chain := slip10MasterKeyEd25519(seed)
	for _, idx := range path {
		nextKey, nextChain, err := slip10CKDEd25519(key, chain, idx)
		clear(key)
		clear(chain)
		if err != nil {
			return nil, err
		}
		key, chain = nextKey, nextChain
	}
	clear(chain)
	out := append([]byte(nil), key...)
	clear(key)
	return out, nil
}

func deriveSOLFromSeed(seed []byte) (string, string, error) {
	child, err := deriveEd25519Key(seed, solanaDefaultPath)
	if err != nil {
		return "", "", err
	}
	defer clear(child)
	if len(child) != ed25519.SeedSize {
		return "", "", fmt.Errorf("invalid Ed25519 seed length %d", len(child))
	}
	priv := solana.PrivateKey(ed25519.NewKeyFromSeed(child))
	return priv.PublicKey().String(), priv.String(), nil
}
