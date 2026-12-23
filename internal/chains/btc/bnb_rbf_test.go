package btc

import (
	"encoding/hex"
	"testing"

	"github.com/btcsuite/btcd/btcec/v2"
	"github.com/btcsuite/btcd/btcutil"
	"github.com/btcsuite/btcd/chaincfg"
)

func TestSelectCoinsBnBCapsSearch(t *testing.T) {
	utxos := make([]UTXO, 24)
	for i := range utxos {
		utxos[i] = UTXO{
			TxID:      "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			Vout:      uint32(i),
			ValueSats: 10_000 + int64(i)*100,
		}
	}
	res, err := SelectCoinsBnB(utxos, 50_000, 1)
	if err != nil {
		t.Fatalf("capped BnB should fall back instead of hanging: %v", err)
	}
	if res == nil || res.TotalInput < 50_000 {
		t.Fatalf("expected a fallback selection, got %+v", res)
	}
}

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

	origHex, err := BuildAndSignP2WPKH(wif.String(), recipientAddr, selfAddr, 100_000, sel)
	if err != nil {
		t.Fatalf("BuildAndSignP2WPKH 失败: %v", err)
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

func TestSelectCoinsBnBRejectsDuplicateAndOverflow(t *testing.T) {
	dup := []UTXO{
		{TxID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Vout: 0, ValueSats: 80_000},
		{TxID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Vout: 0, ValueSats: 80_000},
	}
	if _, err := SelectCoinsBnB(dup, 50_000, 1); err == nil {
		t.Fatal("期望拦截重复 UTXO")
	}
	huge := []UTXO{{TxID: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", Vout: 0, ValueSats: maxSats + 1}}
	if _, err := SelectCoinsBnB(huge, 50_000, 1); err == nil {
		t.Fatal("期望拦截超额输入")
	}
}

func TestBuildAndSignP2WPKHRejectsUncompressedWIF(t *testing.T) {
	privBytes, _ := hex.DecodeString("1111111111111111111111111111111111111111111111111111111111111111")
	privKey, _ := btcec.PrivKeyFromBytes(privBytes)
	wif, err := btcutil.NewWIF(privKey, &chaincfg.MainNetParams, false)
	if err != nil {
		t.Fatal(err)
	}
	sel := &CoinSelectionResult{
		Selected:   []UTXO{{TxID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Vout: 0, ValueSats: 200_000}},
		TotalInput: 200_000,
		FeeSats:    1_500,
		ChangeSats: 98_500,
	}
	if _, err := BuildAndSignP2WPKH(wif.String(), "bc1qw508d6qejxtdg4y5r3zarvary0c5xw7kv8f3t4", "bc1qw508d6qejxtdg4y5r3zarvary0c5xw7kv8f3t4", 100_000, sel); err == nil {
		t.Fatal("期望拦截未压缩 WIF")
	}
}

func TestOutputScriptRejectsRawPubKey(t *testing.T) {
	privBytes, _ := hex.DecodeString("1111111111111111111111111111111111111111111111111111111111111111")
	priv, _ := btcec.PrivKeyFromBytes(privBytes)
	raw, err := btcutil.NewAddressPubKey(priv.PubKey().SerializeCompressed(), &chaincfg.MainNetParams)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := outputScript(raw.String()); err == nil {
		t.Fatal("期望拦截原始公钥脚本")
	}
}
