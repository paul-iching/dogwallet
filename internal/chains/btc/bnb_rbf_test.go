package btc

import (
	"encoding/hex"
	"testing"

	"github.com/btcsuite/btcd/btcec/v2"
	"github.com/btcsuite/btcd/btcutil"
	"github.com/btcsuite/btcd/chaincfg"
)

func TestSelectCoinsBnB_ExactAndChange(t *testing.T) {
	utxos := []UTXO{
		{TxID: "1111111111111111111111111111111111111111111111111111111111111111", Vout: 0, ValueSats: 50_000},
		{TxID: "2222222222222222222222222222222222222222222222222222222222222222", Vout: 1, ValueSats: 30_000},
		{TxID: "3333333333333333333333333333333333333333333333333333333333333333", Vout: 0, ValueSats: 100_000},
	}
	res, err := SelectCoinsBnB(utxos, 48_800, 10)
	if err != nil || len(res.Selected) != 1 || res.Selected[0].ValueSats != 50_000 {
		t.Fatalf("SelectCoinsBnB 结果不符: %+v, err=%v", res, err)
	}
}

func TestBuildSignAndRBFReplaceP2WPKH(t *testing.T) {
	privBytes, _ := hex.DecodeString("1111111111111111111111111111111111111111111111111111111111111111")
	privKey, _ := btcec.PrivKeyFromBytes(privBytes)
	wif, _ := btcutil.NewWIF(privKey, &chaincfg.MainNetParams, true)

	pubHash := btcutil.Hash160(wif.SerializePubKey())
	selfAddrObj, _ := btcutil.NewAddressWitnessPubKeyHash(pubHash, &chaincfg.MainNetParams)
	selfAddr := selfAddrObj.EncodeAddress()
	recipientAddr := "bc1qw508d6qejxtdg4y5r3zarvary0c5xw7kv8f3t4"

	prevIn := PrevUTXO{TxID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Vout: 0, ValueSats: 200_000}
	sel := &CoinSelectionResult{Selected: []UTXO{{TxID: prevIn.TxID, Vout: prevIn.Vout, ValueSats: prevIn.ValueSats}}, TotalInput: 200_000, FeeSats: 1_500, ChangeSats: 98_500}

	if _, e := BuildAndSignP2WPKH(wif.String(), recipientAddr, recipientAddr, 100_000, sel); e == nil {
		t.Fatal("accepted external change")
	}
	bad := *sel
	bad.FeeSats++
	if _, e := BuildAndSignP2WPKH(wif.String(), recipientAddr, selfAddr, 100_000, &bad); e == nil {
		t.Fatal("unbalanced transaction")
	}
	bad = *sel
	bad.Selected = append(bad.Selected, bad.Selected[0])
	bad.TotalInput *= 2
	bad.ChangeSats += prevIn.ValueSats
	if _, e := BuildAndSignP2WPKH(wif.String(), recipientAddr, selfAddr, 100_000, &bad); e == nil {
		t.Fatal("duplicate inputs")
	}
	origHex, err := BuildAndSignP2WPKH(wif.String(), recipientAddr, selfAddr, 100_000, sel)
	if err != nil {
		t.Fatalf("BuildAndSignP2WPKH 失败: %v", err)
	}
	if _, e := CancelP2WPKH(wif.String(), origHex, []PrevUTXO{prevIn}, nil, recipientAddr, 40, nil); e == nil {
		t.Fatal("external refund")
	}
	wrong := prevIn
	wrong.ValueSats++
	if _, e := SpeedUpP2WPKH(wif.String(), origHex, []PrevUTXO{wrong}, nil, selfAddr, 40, nil); e == nil {
		t.Fatal("accepted wrong prior value")
	}
	speedRes, err := SpeedUpP2WPKH(wif.String(), origHex, []PrevUTXO{prevIn}, nil, selfAddr, 35, &chaincfg.MainNetParams)
	if err != nil || speedRes.NewFeeSats <= 1_500 {
		t.Fatalf("SpeedUpP2WPKH 失败: %+v, err=%v", speedRes, err)
	}
	cancelRes, err := CancelP2WPKH(wif.String(), origHex, []PrevUTXO{prevIn}, nil, selfAddr, 40, &chaincfg.MainNetParams)
	if err != nil || cancelRes.NewTxID == speedRes.NewTxID {
		t.Fatalf("CancelP2WPKH 失败: %+v, err=%v", cancelRes, err)
	}
}
