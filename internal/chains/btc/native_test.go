package btc

import (
	"encoding/hex"
	"testing"

	"github.com/btcsuite/btcd/btcec/v2"
	"github.com/btcsuite/btcd/btcec/v2/schnorr"
	"github.com/btcsuite/btcd/btcutil"
	"github.com/btcsuite/btcd/chaincfg"
	"github.com/btcsuite/btcd/txscript"
)

func TestIsNativeSegWit(t *testing.T) {
	if !IsNativeSegWit("bc1qw508d6qejxtdg4y5r3zarvary0c5xw7kv8f3t4") {
		t.Fatal("p2wpkh")
	}
	if IsNativeSegWit("1BgGZ9tcN4rm9KBzDn7KprQz87SZ26SAMH") {
		t.Fatal("legacy")
	}
	if IsNativeSegWit("bc1p5d7rjq7g6rdk2yhzks9smlaqtedr4dekq08ge8ztwac72sfr9rusxg3297") {
		t.Fatal("taproot")
	}
}

func TestBuildAndSignP2WPKHRejectsTaprootAndLegacyChange(t *testing.T) {
	privBytes, _ := hex.DecodeString("1111111111111111111111111111111111111111111111111111111111111111")
	privKey, _ := btcec.PrivKeyFromBytes(privBytes)
	wif, _ := btcutil.NewWIF(privKey, &chaincfg.MainNetParams, true)
	pubHash := btcutil.Hash160(wif.SerializePubKey())
	selfAddrObj, _ := btcutil.NewAddressWitnessPubKeyHash(pubHash, &chaincfg.MainNetParams)
	selfAddr := selfAddrObj.EncodeAddress()
	legacy, _ := btcutil.NewAddressPubKeyHash(pubHash, &chaincfg.MainNetParams)
	tapKey := txscript.ComputeTaprootKeyNoScript(wif.PrivKey.PubKey())
	tapAddr, _ := btcutil.NewAddressTaproot(schnorr.SerializePubKey(tapKey), &chaincfg.MainNetParams)
	recipient := "bc1qw508d6qejxtdg4y5r3zarvary0c5xw7kv8f3t4"
	sel := &CoinSelectionResult{
		Selected:   []UTXO{{TxID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Vout: 0, ValueSats: 200_000}},
		TotalInput: 200_000, FeeSats: 1_500, ChangeSats: 98_500,
	}
	if _, err := BuildAndSignP2WPKH(wif.String(), recipient, tapAddr.EncodeAddress(), 100_000, sel); err == nil {
		t.Fatal("must not sign Taproot change with P2WPKH builder")
	}
	if _, err := BuildAndSignP2WPKH(wif.String(), recipient, legacy.EncodeAddress(), 100_000, sel); err == nil {
		t.Fatal("must not sign Legacy change with P2WPKH builder")
	}
	raw, err := BuildAndSignP2WPKH(wif.String(), recipient, selfAddr, 100_000, sel)
	if err != nil || raw == "" {
		t.Fatalf("native change should sign: %v", err)
	}
}

func TestFormatConfirmedCoinSelect(t *testing.T) {
	utxos := []UTXO{
		{TxID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Vout: 0, ValueSats: 50_000},
		{TxID: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", Vout: 1, ValueSats: 80_000},
	}
	from := "bc1qw508d6qejxtdg4y5r3zarvary0c5xw7kv8f3t4"
	to := "bc1qar0srrr7xfkvy5l643lydnw9re59gtzzwf5mdq"
	sel, err := SelectCoinsForAddress(utxos, 40_000, 20, from, to)
	if err != nil {
		t.Fatal(err)
	}
	if sel.FeeSats <= 0 || len(sel.Selected) == 0 {
		t.Fatalf("selection=%+v", sel)
	}
}
