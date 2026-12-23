package btc

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"

	"strings"

	"github.com/btcsuite/btcd/btcutil"
	"github.com/btcsuite/btcd/chaincfg"
	"github.com/btcsuite/btcd/chaincfg/chainhash"
	"github.com/btcsuite/btcd/txscript"
	"github.com/btcsuite/btcd/wire"
)

const (
	minOutputSats     int64 = 546
	maxSats           int64 = 21_000_000 * 100_000_000
	maxStandardVBytes int64 = 100_000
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

func outputScript(addr string) ([]byte, error) {
	a, err := btcutil.DecodeAddress(addr, &chaincfg.MainNetParams)
	if err != nil || !a.IsForNet(&chaincfg.MainNetParams) {
		return nil, errors.New("需要有效的 Bitcoin 主网地址")
	}
	if _, raw := a.(*btcutil.AddressPubKey); raw {
		return nil, errors.New("不能使用原始公钥")
	}
	return txscript.PayToAddrScript(a)
}

func feeEstimator(source, dest []byte) (func(int, int) int64, error) {
	var base, witness int
	switch {
	case txscript.IsPayToPubKeyHash(source):
		base = 149
	case txscript.IsPayToScriptHash(source):
		base, witness = 64, 109
	case txscript.IsPayToWitnessPubKeyHash(source):
		base, witness = 41, 109
	case txscript.IsPayToTaproot(source):
		base, witness = 41, 66
	default:
		return nil, errors.New("不支持此付款地址")
	}
	outputSize := func(script []byte) int {
		return 8 + wire.VarIntSerializeSize(uint64(len(script))) + len(script)
	}
	return func(inputs, outputs int) int64 {
		stripped := 8 + wire.VarIntSerializeSize(uint64(inputs)) + wire.VarIntSerializeSize(uint64(outputs)) + inputs*base + outputSize(dest)
		if outputs == 2 {
			stripped += outputSize(source)
		}
		weight := stripped * 4
		if witness > 0 {
			weight += 2 + inputs*witness
		}
		return int64((weight + 3) / 4)
	}, nil
}

func validatedInputs(utxos []UTXO) ([]UTXO, error) {
	result := make([]UTXO, 0, len(utxos))
	type outpoint struct {
		hash  [32]byte
		index uint32
	}
	seen := make(map[outpoint]struct{}, len(utxos))
	var total int64
	for _, u := range utxos {
		if len(u.TxID) != 64 {
			return nil, errors.New("无效的 BTC 交易 ID")
		}
		var h [32]byte
		if _, err := hex.Decode(h[:], []byte(u.TxID)); err != nil || u.ValueSats <= 0 || u.ValueSats > maxSats-total {
			return nil, errors.New("无效的 BTC 输入")
		}
		op := outpoint{hash: h, index: u.Vout}
		if _, ok := seen[op]; ok {
			return nil, errors.New("重复的 BTC 输入")
		}
		seen[op] = struct{}{}
		u.TxID = strings.ToLower(u.TxID)
		result = append(result, u)
		total += u.ValueSats
	}
	return result, nil
}

func SelectCoinsForAddress(utxos []UTXO, amount, rate int64, from, to string) (*CoinSelectionResult, error) {
	source, err := outputScript(from)
	if err != nil {
		return nil, err
	}
	dest, err := outputScript(to)
	if err != nil {
		return nil, err
	}
	estimate, err := feeEstimator(source, dest)
	if err != nil {
		return nil, err
	}
	return selectCoins(utxos, amount, rate, estimate)
}

func SelectCoinsBnB(utxos []UTXO, targetSats int64, feeRateSatVB int64) (*CoinSelectionResult, error) {
	return selectCoins(utxos, targetSats, feeRateSatVB, estimateP2WPKHVBytes)
}

func selectCoins(utxos []UTXO, targetSats int64, feeRateSatVB int64, estimate func(int, int) int64) (*CoinSelectionResult, error) {
	if targetSats < minOutputSats || targetSats > maxSats {
		return nil, errors.New("转账金额超出钱包允许范围")
	}
	if feeRateSatVB < 1 {
		feeRateSatVB = 1
	}
	if feeRateSatVB > maxSats/maxStandardVBytes {
		return nil, errors.New("费率过大")
	}
	sorted, err := validatedInputs(utxos)
	if err != nil {
		return nil, err
	}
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
			feeNoChange := estimate(len(chosen), 1) * feeRateSatVB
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
		fee2Out := estimate(len(acc), 2) * feeRateSatVB
		if sum >= targetSats+fee2Out+dustLimit {
			return &CoinSelectionResult{Selected: acc, TotalInput: sum, FeeSats: fee2Out, ChangeSats: sum - targetSats - fee2Out}, nil
		}
	}
	return nil, errors.New("可用 UTXO 余额不足以支付转账及矿工费")
}

func BuildAndSignP2WPKH(wifStr, toAddrStr, changeAddrStr string, amountSats int64, sel *CoinSelectionResult) (string, error) {
	if sel == nil || amountSats < minOutputSats || amountSats > maxSats || len(sel.Selected) == 0 {
		return "", errors.New("无效交易金额或选币结果")
	}
	if sel.FeeSats <= 0 || sel.ChangeSats < 0 || (sel.ChangeSats > 0 && sel.ChangeSats < minOutputSats) {
		return "", errors.New("转账金额、费用或找零无效")
	}
	wif, err := btcutil.DecodeWIF(wifStr)
	if err != nil {
		return "", err
	}
	if !wif.CompressPubKey {
		return "", errors.New("需要压缩公钥的 WIF")
	}
	params := &chaincfg.MainNetParams
	toScript, err := outputScript(toAddrStr)
	if err != nil {
		return "", err
	}

	tx := wire.NewMsgTx(2)
	prevFetcher := txscript.NewMultiPrevOutFetcher(nil)
	selfPubHash := btcutil.Hash160(wif.SerializePubKey())
	selfP2WPKH, err := btcutil.NewAddressWitnessPubKeyHash(selfPubHash, params)
	if err != nil {
		return "", err
	}
	if !IsNativeSegWit(changeAddrStr) || changeAddrStr != selfP2WPKH.EncodeAddress() {
		return "", errors.New("找零必须回到本账户 Native SegWit 地址")
	}
	selfPkScript, err := txscript.PayToAddrScript(selfP2WPKH)
	if err != nil {
		return "", err
	}
	var sum int64
	seen := make(map[wire.OutPoint]struct{})

	for _, u := range sel.Selected {
		h, err := chainhash.NewHashFromStr(u.TxID)
		if err != nil || len(u.TxID) != 64 || u.ValueSats <= 0 || u.ValueSats > maxSats-sum {
			return "", errors.New("无效的 BTC 输入")
		}
		sum += u.ValueSats
		op := wire.OutPoint{Hash: *h, Index: u.Vout}
		if _, dup := seen[op]; dup {
			return "", errors.New("重复的 BTC 输入")
		}
		seen[op] = struct{}{}
		txIn := wire.NewTxIn(&op, nil, nil)
		txIn.Sequence = 0xfffffffd // 启用 BIP-125 RBF
		tx.AddTxIn(txIn)
		prevFetcher.AddPrevOut(op, wire.NewTxOut(u.ValueSats, selfPkScript))
	}
	if sum != sel.TotalInput || sum < amountSats || sel.FeeSats > sum-amountSats || sum-amountSats-sel.FeeSats != sel.ChangeSats {
		return "", errors.New("输入总额与转账、费用、找零不匹配")
	}

	tx.AddTxOut(wire.NewTxOut(amountSats, toScript))
	if sel.ChangeSats >= minOutputSats {
		chAddr, err := btcutil.DecodeAddress(changeAddrStr, params)
		if err != nil {
			return "", err
		}
		chScript, err := txscript.PayToAddrScript(chAddr)
		if err != nil {
			return "", err
		}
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
	if !wif.CompressPubKey {
		return nil, errors.New("需要压缩公钥的 WIF")
	}
	newTx := wire.NewMsgTx(2)
	prevFetcher := txscript.NewMultiPrevOutFetcher(nil)
	selfPubHash := btcutil.Hash160(wif.SerializePubKey())
	selfP2WPKH, err := btcutil.NewAddressWitnessPubKeyHash(selfPubHash, params)
	if err != nil {
		return nil, err
	}
	selfPkScript, err := txscript.PayToAddrScript(selfP2WPKH)
	if err != nil {
		return nil, err
	}

	for _, in := range allInputs {
		h, err := chainhash.NewHashFromStr(in.TxID)
		if err != nil {
			return nil, err
		}
		op := wire.OutPoint{Hash: *h, Index: in.Vout}
		txIn := wire.NewTxIn(&op, nil, nil)
		txIn.Sequence = 0xfffffffd
		newTx.AddTxIn(txIn)
		prevFetcher.AddPrevOut(op, wire.NewTxOut(in.ValueSats, selfPkScript))
	}

	newTx.AddTxOut(wire.NewTxOut(recipientOut.Value, recipientOut.PkScript))
	if newChange >= minOutputSats {
		chAddr, err := btcutil.DecodeAddress(changeAddrStr, params)
		if err != nil {
			return nil, err
		}
		chScript, err := txscript.PayToAddrScript(chAddr)
		if err != nil {
			return nil, err
		}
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
	if err := newTx.Serialize(&outBuf); err != nil {
		return nil, err
	}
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
	if !wif.CompressPubKey {
		return nil, errors.New("需要压缩公钥的 WIF")
	}
	newTx := wire.NewMsgTx(2)
	prevFetcher := txscript.NewMultiPrevOutFetcher(nil)
	selfAddr, err := btcutil.DecodeAddress(selfAddrStr, params)
	if err != nil {
		return nil, err
	}
	selfScript, err := txscript.PayToAddrScript(selfAddr)
	if err != nil {
		return nil, err
	}

	for _, in := range prevInputs {
		h, err := chainhash.NewHashFromStr(in.TxID)
		if err != nil {
			return nil, err
		}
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
	if err := newTx.Serialize(&outBuf); err != nil {
		return nil, err
	}
	return &RBFReplaceResult{
		NewTxID:    newTx.TxHash().String(),
		RawTxHex:   hex.EncodeToString(outBuf.Bytes()),
		NewFeeSats: newFee,
	}, nil
}
