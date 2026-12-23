package btc

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"

	"github.com/btcsuite/btcd/btcutil"
	"github.com/btcsuite/btcd/chaincfg"
	"github.com/btcsuite/btcd/chaincfg/chainhash"
	"github.com/btcsuite/btcd/txscript"
	"github.com/btcsuite/btcd/wire"
)

type UTXO struct {
	TxID      string `json:"txid"`
	Vout      uint32 `json:"vout"`
	ValueSats int64  `json:"value_sats"`
}

type PrevUTXO struct {
	TxID      string `json:"txid"`
	Vout      uint32 `json:"vout"`
	ValueSats int64  `json:"value_sats"`
}

type CoinSelectionResult struct {
	Selected   []UTXO
	TotalInput int64
	FeeSats    int64
	ChangeSats int64
}

type RBFReplaceResult struct {
	NewTxID    string
	RawTxHex   string
	NewFeeSats int64
}

func estimateP2WPKHVBytes(numIn, numOut int) int64 {
	return int64(11 + numIn*68 + numOut*31)
}

func SelectCoinsBnB(utxos []UTXO, targetSats int64, feeRateSatVB int64) (*CoinSelectionResult, error) {
	if targetSats <= 0 {
		return nil, errors.New("目标转账金额必须大于 0")
	}
	if feeRateSatVB < 1 {
		feeRateSatVB = 1
	}
	sorted := append([]UTXO(nil), utxos...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].ValueSats > sorted[j].ValueSats })

	const dustLimit int64 = 546
	const maxBnBNodes = 10_000
	var bestSel []UTXO
	var bestWaste int64 = 1<<62 - 1
	var visited int

	var dfs func(idx int, curSum int64, chosen []UTXO)
	dfs = func(idx int, curSum int64, chosen []UTXO) {
		if visited >= maxBnBNodes {
			return
		}
		visited++
		if len(chosen) > 0 {
			feeNoChange := estimateP2WPKHVBytes(len(chosen), 1) * feeRateSatVB
			diff := curSum - (targetSats + feeNoChange)
			if diff >= 0 && diff <= dustLimit {
				if diff < bestWaste {
					bestWaste = diff
					bestSel = append([]UTXO(nil), chosen...)
				}
				return
			}
			if diff > dustLimit {
				return
			}
		}
		if idx >= len(sorted) {
			return
		}
		dfs(idx+1, curSum+sorted[idx].ValueSats, append(chosen, sorted[idx]))
		dfs(idx+1, curSum, chosen)
	}
	dfs(0, 0, nil)

	if len(bestSel) > 0 {
		var total int64
		for _, u := range bestSel {
			total += u.ValueSats
		}
		return &CoinSelectionResult{Selected: bestSel, TotalInput: total, FeeSats: total - targetSats, ChangeSats: 0}, nil
	}

	// 回退至带找零累计选币
	var acc []UTXO
	var sum int64
	for _, u := range sorted {
		acc = append(acc, u)
		sum += u.ValueSats
		fee2Out := estimateP2WPKHVBytes(len(acc), 2) * feeRateSatVB
		if sum >= targetSats+fee2Out+dustLimit {
			return &CoinSelectionResult{Selected: acc, TotalInput: sum, FeeSats: fee2Out, ChangeSats: sum - targetSats - fee2Out}, nil
		}
	}
	return nil, errors.New("可用 UTXO 余额不足以支付转账及矿工费")
}

func BuildAndSignP2WPKH(wifStr, toAddrStr, changeAddrStr string, amountSats int64, sel *CoinSelectionResult) (string, error) {
	wif, err := btcutil.DecodeWIF(wifStr)
	if err != nil {
		return "", err
	}
	params := &chaincfg.MainNetParams
	toAddr, err := btcutil.DecodeAddress(toAddrStr, params)
	if err != nil {
		return "", err
	}
	toScript, err := txscript.PayToAddrScript(toAddr)
	if err != nil {
		return "", err
	}

	tx := wire.NewMsgTx(2)
	prevFetcher := txscript.NewMultiPrevOutFetcher(nil)

	for _, u := range sel.Selected {
		h, err := chainhash.NewHashFromStr(u.TxID)
		if err != nil {
			return "", err
		}
		op := wire.OutPoint{Hash: *h, Index: u.Vout}
		txIn := wire.NewTxIn(&op, nil, nil)
		txIn.Sequence = 0xfffffffd // 启用 BIP-125 RBF
		tx.AddTxIn(txIn)

		selfPubHash := btcutil.Hash160(wif.SerializePubKey())
		selfP2WPKH, _ := btcutil.NewAddressWitnessPubKeyHash(selfPubHash, params)
		selfPkScript, _ := txscript.PayToAddrScript(selfP2WPKH)
		prevFetcher.AddPrevOut(op, wire.NewTxOut(u.ValueSats, selfPkScript))
	}

	tx.AddTxOut(wire.NewTxOut(amountSats, toScript))
	if sel.ChangeSats >= 546 {
		chAddr, err := btcutil.DecodeAddress(changeAddrStr, params)
		if err != nil {
			return "", err
		}
		chScript, _ := txscript.PayToAddrScript(chAddr)
		tx.AddTxOut(wire.NewTxOut(sel.ChangeSats, chScript))
	}

	sigHashes := txscript.NewTxSigHashes(tx, prevFetcher)
	for i := range tx.TxIn {
		outPoint := tx.TxIn[i].PreviousOutPoint
		prevOut := prevFetcher.FetchPrevOutput(outPoint)
		witness, err := txscript.WitnessSignature(tx, sigHashes, i, prevOut.Value, prevOut.PkScript, txscript.SigHashAll, wif.PrivKey, true)
		if err != nil {
			return "", err
		}
		tx.TxIn[i].Witness = witness
	}

	var buf bytes.Buffer
	if err := tx.Serialize(&buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf.Bytes()), nil
}

func SpeedUpP2WPKH(wifStr, origRawTxHex string, prevInputs, extraUTXOs []PrevUTXO, changeAddrStr string, targetFeeRate int64, params *chaincfg.Params) (*RBFReplaceResult, error) {
	if params == nil {
		params = &chaincfg.MainNetParams
	}
	rawBytes, err := hex.DecodeString(origRawTxHex)
	if err != nil {
		return nil, err
	}
	origTx := wire.NewMsgTx(2)
	if err := origTx.Deserialize(bytes.NewReader(rawBytes)); err != nil {
		return nil, err
	}
	if len(origTx.TxOut) == 0 {
		return nil, errors.New("原交易无有效输出")
	}

	var totalIn int64
	for _, in := range prevInputs {
		totalIn += in.ValueSats
	}
	recipientOut := origTx.TxOut[0]
	newFee := estimateP2WPKHVBytes(len(prevInputs), 2) * targetFeeRate
	newChange := totalIn - recipientOut.Value - newFee

	allInputs := append([]PrevUTXO(nil), prevInputs...)
	for _, ex := range extraUTXOs {
		if newChange >= 546 {
			break
		}
		allInputs = append(allInputs, ex)
		totalIn += ex.ValueSats
		newFee = estimateP2WPKHVBytes(len(allInputs), 2) * targetFeeRate
		newChange = totalIn - recipientOut.Value - newFee
	}
	if newChange < 0 {
		return nil, errors.New("余额不足以支付加速后的更高矿工费")
	}

	wif, err := btcutil.DecodeWIF(wifStr)
	if err != nil {
		return nil, err
	}
	newTx := wire.NewMsgTx(2)
	prevFetcher := txscript.NewMultiPrevOutFetcher(nil)
	selfPubHash := btcutil.Hash160(wif.SerializePubKey())
	selfP2WPKH, _ := btcutil.NewAddressWitnessPubKeyHash(selfPubHash, params)
	selfPkScript, _ := txscript.PayToAddrScript(selfP2WPKH)

	for _, in := range allInputs {
		h, _ := chainhash.NewHashFromStr(in.TxID)
		op := wire.OutPoint{Hash: *h, Index: in.Vout}
		txIn := wire.NewTxIn(&op, nil, nil)
		txIn.Sequence = 0xfffffffd
		newTx.AddTxIn(txIn)
		prevFetcher.AddPrevOut(op, wire.NewTxOut(in.ValueSats, selfPkScript))
	}

	newTx.AddTxOut(wire.NewTxOut(recipientOut.Value, recipientOut.PkScript))
	if newChange >= 546 {
		chAddr, _ := btcutil.DecodeAddress(changeAddrStr, params)
		chScript, _ := txscript.PayToAddrScript(chAddr)
		newTx.AddTxOut(wire.NewTxOut(newChange, chScript))
	}

	sigHashes := txscript.NewTxSigHashes(newTx, prevFetcher)
	for i := range newTx.TxIn {
		prevOut := prevFetcher.FetchPrevOutput(newTx.TxIn[i].PreviousOutPoint)
		wit, err := txscript.WitnessSignature(newTx, sigHashes, i, prevOut.Value, prevOut.PkScript, txscript.SigHashAll, wif.PrivKey, true)
		if err != nil {
			return nil, err
		}
		newTx.TxIn[i].Witness = wit
	}

	var outBuf bytes.Buffer
	_ = newTx.Serialize(&outBuf)
	return &RBFReplaceResult{
		NewTxID:    newTx.TxHash().String(),
		RawTxHex:   hex.EncodeToString(outBuf.Bytes()),
		NewFeeSats: newFee,
	}, nil
}

func CancelP2WPKH(wifStr, origRawTxHex string, prevInputs, extraUTXOs []PrevUTXO, selfAddrStr string, targetFeeRate int64, params *chaincfg.Params) (*RBFReplaceResult, error) {
	if params == nil {
		params = &chaincfg.MainNetParams
	}
	var totalIn int64
	for _, in := range prevInputs {
		totalIn += in.ValueSats
	}
	newFee := estimateP2WPKHVBytes(len(prevInputs), 1) * targetFeeRate
	refundSats := totalIn - newFee
	if refundSats < 546 {
		return nil, fmt.Errorf("输入总额不足以支付取消矿工费 (%d sats)", newFee)
	}

	wif, err := btcutil.DecodeWIF(wifStr)
	if err != nil {
		return nil, err
	}
	newTx := wire.NewMsgTx(2)
	prevFetcher := txscript.NewMultiPrevOutFetcher(nil)
	selfAddr, err := btcutil.DecodeAddress(selfAddrStr, params)
	if err != nil {
		return nil, err
	}
	selfScript, _ := txscript.PayToAddrScript(selfAddr)

	for _, in := range prevInputs {
		h, _ := chainhash.NewHashFromStr(in.TxID)
		op := wire.OutPoint{Hash: *h, Index: in.Vout}
		txIn := wire.NewTxIn(&op, nil, nil)
		txIn.Sequence = 0xfffffffd
		newTx.AddTxIn(txIn)
		prevFetcher.AddPrevOut(op, wire.NewTxOut(in.ValueSats, selfScript))
	}
	newTx.AddTxOut(wire.NewTxOut(refundSats, selfScript))

	sigHashes := txscript.NewTxSigHashes(newTx, prevFetcher)
	for i := range newTx.TxIn {
		prevOut := prevFetcher.FetchPrevOutput(newTx.TxIn[i].PreviousOutPoint)
		wit, err := txscript.WitnessSignature(newTx, sigHashes, i, prevOut.Value, prevOut.PkScript, txscript.SigHashAll, wif.PrivKey, true)
		if err != nil {
			return nil, err
		}
		newTx.TxIn[i].Witness = wit
	}

	var outBuf bytes.Buffer
	_ = newTx.Serialize(&outBuf)
	return &RBFReplaceResult{
		NewTxID:    newTx.TxHash().String(),
		RawTxHex:   hex.EncodeToString(outBuf.Bytes()),
		NewFeeSats: newFee,
	}, nil
}
