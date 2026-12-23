package btc

import (
	"bytes"
	"encoding/hex"
	"strings"
	"testing"

	"dogwallet/internal/bitcoin"

	"github.com/btcsuite/btcd/btcec/v2"
	"github.com/btcsuite/btcd/btcutil"
	"github.com/btcsuite/btcd/chaincfg"
	"github.com/btcsuite/btcd/wire"
)

func TestAllBitcoinFormatPairs(t *testing.T) {
	key, _ := btcec.PrivKeyFromBytes(bytes.Repeat([]byte{1}, 32))
	dest, _ := btcec.PrivKeyFromBytes(bytes.Repeat([]byte{2}, 32))
	wif, _ := btcutil.NewWIF(key, &chaincfg.MainNetParams, true)
	recipient, _ := btcutil.NewWIF(dest, &chaincfg.MainNetParams, true)
	inputs := []UTXO{{strings.Repeat("aa", 32), 1, 60000}, {strings.Repeat("bb", 32), 2, 60000}}
	for i := range (bitcoin.Addresses{}) {
		f := bitcoin.Format(i)
		self, _ := bitcoin.Address(wif, f)
		for j := range (bitcoin.Addresses{}) {
			other, _ := bitcoin.Address(recipient, bitcoin.Format(j))
			from, to := self.EncodeAddress(), other.EncodeAddress()
			t.Run(f.Name()+"-"+bitcoin.Format(j).Name(), func(t *testing.T) {
				sel, err := SelectCoinsForAddress(inputs, 100000, 20, from, to)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := BuildAndSign(f, wif.String(), to, to, 100000, sel); err == nil {
					t.Fatal("accepted external change")
				}
				raw, err := BuildAndSign(f, wif.String(), to, from, 100000, sel)
				if err != nil {
					t.Fatal(err)
				}
				data, _ := hex.DecodeString(raw)
				var tx wire.MsgTx
				if err := tx.Deserialize(bytes.NewReader(data)); err != nil {
					t.Fatal(err)
				}
				vs := (tx.SerializeSizeStripped()*3 + len(data) + 3) / 4
				if sel.FeeSats < int64(vs*20) || sel.FeeSats > int64((vs+6)*20) {
					t.Fatalf("fee %d, size %d", sel.FeeSats, vs)
				}
				change, _ := outputScript(from)
				target, _ := outputScript(to)
				if len(tx.TxOut) != 2 || !bytes.Equal(tx.TxOut[1].PkScript, change) || !bytes.Equal(tx.TxOut[0].PkScript, target) {
					t.Fatal("output mismatch")
				}
				for _, in := range tx.TxIn {
					if (len(in.SignatureScript) > 0) != (f == bitcoin.Legacy || f == bitcoin.Nested) || (len(in.Witness) > 0) != (f != bitcoin.Legacy) {
						t.Fatal("wrong unlock script")
					}
				}
			})
		}
	}
}

func TestVerifyPrevious(t *testing.T) {
	prev := wire.NewMsgTx(2)
	prev.AddTxIn(wire.NewTxIn(&wire.OutPoint{}, nil, nil))
	script := []byte{81}
	prev.AddTxOut(wire.NewTxOut(90000, script))
	var buf bytes.Buffer
	if err := prev.Serialize(&buf); err != nil {
		t.Fatal(err)
	}
	raw := hex.EncodeToString(buf.Bytes())
	input := UTXO{prev.TxHash().String(), 0, 90000}
	if err := verifyPrevious(strings.NewReader(raw), script, input); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []UTXO{{input.TxID, 0, 89999}, {input.TxID, 1, 90000}, {strings.Repeat("ab", 32), 0, 90000}} {
		if verifyPrevious(strings.NewReader(raw), script, bad) == nil {
			t.Fatal("accepted inconsistent input")
		}
	}
	if verifyPrevious(strings.NewReader(raw), []byte{82}, input) == nil {
		t.Fatal("wrong script")
	}
}
