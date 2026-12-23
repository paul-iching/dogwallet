package btc

import (
	"github.com/btcsuite/btcd/btcutil"
	"github.com/btcsuite/btcd/chaincfg"
)

func IsNativeSegWit(addr string) bool {
	decoded, err := btcutil.DecodeAddress(addr, &chaincfg.MainNetParams)
	if err != nil || !decoded.IsForNet(&chaincfg.MainNetParams) {
		return false
	}
	_, ok := decoded.(*btcutil.AddressWitnessPubKeyHash)
	return ok
}
