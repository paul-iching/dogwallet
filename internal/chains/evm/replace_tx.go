package evm

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
)

type BumpResult struct {
	NewTxHash string
	Nonce     uint64
	NewTipCap *big.Int
	NewFeeCap *big.Int
}

func calcBumpedFees(origTip, origFee *big.Int) (newTip, newFee *big.Int) {
	if origTip == nil {
		origTip = big.NewInt(1_000_000_000)
	}
	if origFee == nil {
		origFee = new(big.Int).Set(origTip)
	}
	// ceil(x * 11 / 10)
	ceil110 := func(x *big.Int) *big.Int {
		num := new(big.Int).Mul(x, big.NewInt(11))
		num.Add(num, big.NewInt(9))
		return num.Div(num, big.NewInt(10))
	}

	newFee = ceil110(origFee)
	tipPlus2Gwei := new(big.Int).Add(origTip, big.NewInt(2_000_000_000))
	tip110 := ceil110(origTip)
	if tipPlus2Gwei.Cmp(tip110) > 0 {
		newTip = tipPlus2Gwei
	} else {
		newTip = tip110
	}
	if newFee.Cmp(newTip) < 0 {
		newFee = new(big.Int).Set(newTip)
	}
	return newTip, newFee
}

type ReplacementClient interface {
	ethereum.TransactionReader
	ethereum.TransactionSender
	ethereum.ChainIDReader
}

// Replacement is a fixed transaction prepared for one chain and one pending hash.
type Replacement struct {
	original common.Hash
	owner    common.Address
	tx       *types.Transaction
	expires  time.Time
}

func (r *Replacement) MaxFee() *big.Int {
	return new(big.Int).Mul(r.tx.GasFeeCap(), new(big.Int).SetUint64(r.tx.Gas()))
}
func (r *Replacement) Expires() time.Time { return r.expires }
func (r *Replacement) Nonce() uint64      { return r.tx.Nonce() }
func (r *Replacement) Target() string     { return r.tx.To().Hex() }
func (r *Replacement) Amount() string     { return r.tx.Value().String() }

func pending(ctx context.Context, cli ReplacementClient, hash common.Hash, expectedID uint64) (*types.Transaction, error) {
	id, err := cli.ChainID(ctx)
	if err != nil || id == nil || !id.IsUint64() || id.Sign() <= 0 || id.Uint64() != expectedID {
		return nil, errors.New("无法核对原交易的网络 ID")
	}
	if receipt, e := cli.TransactionReceipt(ctx, hash); e == nil || receipt != nil {
		return nil, errors.New("交易已上链确认，无需替换")
	} else if !errors.Is(e, ethereum.NotFound) {
		return nil, errors.New("无法确认交易回执")
	}
	tx, waiting, e := cli.TransactionByHash(ctx, hash)
	if e != nil || tx == nil || !waiting || tx.Hash() != hash || tx.ChainId().Cmp(id) != 0 {
		return nil, errors.New("待确认的交易哈希或网络不匹配")
	}
	return tx, nil
}

func PrepareReplacement(ctx context.Context, cli ReplacementClient, hash, owner string, chainID uint64, cancel bool) (*Replacement, error) {
	var orig common.Hash
	if orig.UnmarshalText([]byte(hash)) != nil || !common.IsHexAddress(owner) {
		return nil, errors.New("原交易标识无效")
	}
	tx, err := pending(ctx, cli, orig, chainID)
	if err != nil {
		return nil, err
	}
	id := tx.ChainId()
	sender, err := types.Sender(types.LatestSignerForChainID(id), tx)
	if err != nil || sender != common.HexToAddress(owner) {
		return nil, errors.New("原交易不属于当前账户")
	}
	if tx.Type() != types.DynamicFeeTxType || tx.To() == nil || tx.Gas() < 21000 || tx.Gas() > 100000000 {
		return nil, errors.New("不支持该交易的替换")
	}
	tip, fee := calcBumpedFees(tx.GasTipCap(), tx.GasFeeCap())
	if fee.BitLen() > 256 {
		return nil, errors.New("替换费率无效")
	}
	draft := &types.DynamicFeeTx{ChainID: id, Nonce: tx.Nonce(), GasTipCap: tip, GasFeeCap: fee, Gas: tx.Gas(), To: tx.To(), Value: tx.Value(), Data: tx.Data(), AccessList: tx.AccessList()}
	if cancel {
		draft.To = &sender
		draft.Gas = 21000
		draft.Value = new(big.Int)
		draft.Data = nil
		draft.AccessList = nil
	}
	return &Replacement{original: orig, owner: sender, tx: types.NewTx(draft), expires: time.Now().Add(45 * time.Second)}, nil
}

func (r *Replacement) Submit(ctx context.Context, cli ReplacementClient, privHex string, before func(string) error) (*BumpResult, error) {
	if r == nil || r.tx == nil || !time.Now().Before(r.expires) {
		return nil, errors.New("替换预检已过期")
	}
	id := r.tx.ChainId()
	if _, err := pending(ctx, cli, r.original, id.Uint64()); err != nil {
		return nil, err
	}
	raw, err := hex.DecodeString(strings.TrimPrefix(privHex, "0x"))
	defer clear(raw)
	if err != nil {
		return nil, errors.New("签名密钥无效")
	}
	key, err := crypto.ToECDSA(raw)
	if err != nil || crypto.PubkeyToAddress(key.PublicKey) != r.owner {
		return nil, errors.New("签名账户与原交易不匹配")
	}
	signed, err := types.SignTx(r.tx, types.LatestSignerForChainID(id), key)
	if err != nil {
		return nil, err
	}
	if !time.Now().Before(r.expires) {
		return nil, errors.New("替换预检已过期")
	}
	hash := signed.Hash().Hex()
	if before != nil {
		if err := before(hash); err != nil {
			return nil, err
		}
	}
	result := &BumpResult{NewTxHash: hash, Nonce: signed.Nonce(), NewTipCap: signed.GasTipCap(), NewFeeCap: signed.GasFeeCap()}
	return result, cli.SendTransaction(ctx, signed)
}

func replace(ctx context.Context, cli ReplacementClient, privHex, hash string, cancel bool) (*BumpResult, error) {
	key, err := crypto.HexToECDSA(strings.TrimPrefix(privHex, "0x"))
	if err != nil {
		return nil, err
	}
	id, err := cli.ChainID(ctx)
	if err != nil || id == nil || !id.IsUint64() {
		return nil, fmt.Errorf("无法核对网络 ID")
	}
	plan, err := PrepareReplacement(ctx, cli, hash, crypto.PubkeyToAddress(key.PublicKey).Hex(), id.Uint64(), cancel)
	if err != nil {
		return nil, err
	}
	return plan.Submit(ctx, cli, privHex, nil)
}
func SpeedUpTransaction(ctx context.Context, cli ReplacementClient, privHex, hash string) (*BumpResult, error) {
	return replace(ctx, cli, privHex, hash, false)
}
func CancelTransaction(ctx context.Context, cli ReplacementClient, privHex, hash string) (*BumpResult, error) {
	return replace(ctx, cli, privHex, hash, true)
}

// Transfer returns the reviewed recipient and atomic amount for supported transfers.
func (r *Replacement) Transfer() (string, string, error) {
	d := r.tx.Data()
	if len(d) == 0 {
		return r.Target(), r.Amount(), nil
	}
	if len(d) != 68 || r.tx.Value().Sign() != 0 {
		return "", "", errors.New("不支持此类合约替换")
	}
	to := common.BytesToAddress(d[16:36]).Hex()
	n := new(big.Int).SetBytes(d[36:])
	canonical, err := EncodeERC20Transfer(to, n)
	if err != nil || !bytes.Equal(canonical, d) {
		return "", "", errors.New("无法验证代币转账数据")
	}
	return to, n.String(), nil
}
