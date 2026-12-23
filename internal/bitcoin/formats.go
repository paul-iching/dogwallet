// Package bitcoin defines DogWallet's supported Bitcoin mainnet spending accounts.
package bitcoin

import (
	"errors"
	"fmt"

	"github.com/btcsuite/btcd/btcec/v2/schnorr"
	"github.com/btcsuite/btcd/btcutil"
	"github.com/btcsuite/btcd/chaincfg"
	"github.com/btcsuite/btcd/txscript"
)

type Format uint8

const (
	Native Format = iota // existing default
	Taproot
	Nested
	Legacy
	count
)

type Addresses [count]string

func (a Addresses) Find(addr string) (Format, bool) {
	for i, s := range a {
		if s != "" && addr == s {
			return Format(i), true
		}
	}
	return Native, false
}
func (a Addresses) List(fallback string) []string {
	if _, ok := a.Find(fallback); !ok {
		if fallback == "" {
			return nil
		}
		return []string{fallback}
	}
	var out []string
	for _, addr := range a {
		if addr != "" {
			duplicate := false
			for _, prior := range out {
				if prior == addr {
					duplicate = true
					break
				}
			}
			if !duplicate {
				out = append(out, addr)
			}
		}
	}
	return out
}

var descriptors = [...]struct {
	name, prefix string
	purpose      uint32
}{
	{"Native SegWit", "bc1q", 84},
	{"Taproot", "bc1p", 86},
	{"Nested SegWit", "3", 49},
	{"Legacy", "1", 44},
}

func (f Format) Valid() bool { return f < count }
func (f Format) Name() string {
	if !f.Valid() {
		return "Unknown"
	}
	return descriptors[f].name
}
func (f Format) Prefix() string {
	if !f.Valid() {
		return ""
	}
	return descriptors[f].prefix
}
func (f Format) Purpose() uint32 {
	if !f.Valid() {
		return 0
	}
	return descriptors[f].purpose
}
func (f Format) Path() string {
	if !f.Valid() {
		return ""
	}
	return fmt.Sprintf("m/%d'/0'/0'/0/0", f.Purpose())
}

func Address(key *btcutil.WIF, f Format) (btcutil.Address, error) {
	net := &chaincfg.MainNetParams
	if key == nil || key.PrivKey == nil || !key.IsForNet(net) || !key.CompressPubKey {
		return nil, errors.New("需要 Bitcoin 主网压缩 WIF")
	}
	if !f.Valid() {
		return nil, errors.New("未知 Bitcoin 地址格式")
	}
	hash := btcutil.Hash160(key.SerializePubKey())
	switch f {
	case Legacy:
		return btcutil.NewAddressPubKeyHash(hash, net)
	case Taproot:
		pub := txscript.ComputeTaprootKeyNoScript(key.PrivKey.PubKey())
		return btcutil.NewAddressTaproot(schnorr.SerializePubKey(pub), net)
	case Native, Nested:
		a, err := btcutil.NewAddressWitnessPubKeyHash(hash, net)
		if err != nil {
			return nil, err
		}
		if f == Native {
			return a, nil
		}
		program, err := txscript.PayToAddrScript(a)
		if err != nil {
			return nil, err
		}
		return btcutil.NewAddressScriptHash(program, net)
	}
	return nil, errors.New("未知 Bitcoin 地址格式")
}
