package evm

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"strings"

	"crypto/ecdsa"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"
)

// ethTxClient is implemented by *ethclient.Client and simulated.Client.
type ethTxClient interface {
	TransactionReceipt(ctx context.Context, txHash common.Hash) (*types.Receipt, error)
	TransactionByHash(ctx context.Context, hash common.Hash) (*types.Transaction, bool, error)
	ChainID(ctx context.Context) (*big.Int, error)
	SendTransaction(ctx context.Context, tx *types.Transaction) error
}

var _ ethTxClient = (*ethclient.Client)(nil)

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

func loadPendingReplacement(ctx context.Context, cli ethTxClient, privHex, origTxHashHex, confirmedMsg string) (*types.Transaction, *ecdsa.PrivateKey, *big.Int, error) {
	origHash := common.HexToHash(origTxHashHex)
	if origHash == (common.Hash{}) {
		return nil, nil, nil, errors.New("原交易标识无效")
	}
	if receipt, err := cli.TransactionReceipt(ctx, origHash); err == nil || receipt != nil {
		return nil, nil, nil, errors.New(confirmedMsg)
	}
	origTx, isPending, err := cli.TransactionByHash(ctx, origHash)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("未找到原始交易: %w", err)
	}
	if origTx == nil || !isPending {
		return nil, nil, nil, errors.New(confirmedMsg)
	}
	privBytes, err := hex.DecodeString(strings.TrimPrefix(privHex, "0x"))
	if err != nil {
		return nil, nil, nil, err
	}
	defer clear(privBytes)
	ecdsaKey, err := crypto.ToECDSA(privBytes)
	if err != nil {
		return nil, nil, nil, err
	}
	chainID, err := cli.ChainID(ctx)
	if err != nil || chainID == nil || chainID.Sign() <= 0 {
		return nil, nil, nil, errors.New("无法核对原交易的网络 ID")
	}
	if origTx.ChainId() == nil || origTx.ChainId().Cmp(chainID) != 0 {
		return nil, nil, nil, errors.New("待确认的交易哈希或网络不匹配")
	}
	sender, err := types.Sender(types.LatestSignerForChainID(chainID), origTx)
	if err != nil || sender != crypto.PubkeyToAddress(ecdsaKey.PublicKey) {
		return nil, nil, nil, errors.New("原交易不属于当前账户")
	}
	if origTx.Type() != types.DynamicFeeTxType || origTx.To() == nil || origTx.Gas() < 21000 || origTx.Gas() > 100000000 {
		return nil, nil, nil, errors.New("不支持该交易的替换")
	}
	return origTx, ecdsaKey, chainID, nil
}

func SpeedUpTransaction(ctx context.Context, cli ethTxClient, privHex, origTxHashHex string) (*BumpResult, error) {
	origTx, ecdsaKey, chainID, err := loadPendingReplacement(ctx, cli, privHex, origTxHashHex, "交易已上链确认，无需加速")
	if err != nil {
		return nil, err
	}
	newTip, newFee := calcBumpedFees(origTx.GasTipCap(), origTx.GasFeeCap())

	newTx := types.NewTx(&types.DynamicFeeTx{
		ChainID:   chainID,
		Nonce:     origTx.Nonce(),
		GasTipCap: newTip,
		GasFeeCap: newFee,
		Gas:       origTx.Gas(),
		To:        origTx.To(),
		Value:     origTx.Value(),
		Data:      origTx.Data(),
	})

	signedTx, err := types.SignTx(newTx, types.LatestSignerForChainID(chainID), ecdsaKey)
	if err != nil {
		return nil, err
	}
	if err := cli.SendTransaction(ctx, signedTx); err != nil {
		return nil, err
	}
	return &BumpResult{NewTxHash: signedTx.Hash().Hex(), Nonce: origTx.Nonce(), NewTipCap: newTip, NewFeeCap: newFee}, nil
}

func CancelTransaction(ctx context.Context, cli ethTxClient, privHex, origTxHashHex string) (*BumpResult, error) {
	origTx, ecdsaKey, chainID, err := loadPendingReplacement(ctx, cli, privHex, origTxHashHex, "交易已上链确认，无法取消")
	if err != nil {
		return nil, err
	}
	selfAddr := crypto.PubkeyToAddress(ecdsaKey.PublicKey)
	newTip, newFee := calcBumpedFees(origTx.GasTipCap(), origTx.GasFeeCap())

	cancelTx := types.NewTx(&types.DynamicFeeTx{
		ChainID:   chainID,
		Nonce:     origTx.Nonce(),
		GasTipCap: newTip,
		GasFeeCap: newFee,
		Gas:       21000,
		To:        &selfAddr,
		Value:     big.NewInt(0),
		Data:      nil,
	})

	signedTx, err := types.SignTx(cancelTx, types.LatestSignerForChainID(chainID), ecdsaKey)
	if err != nil {
		return nil, err
	}
	if err := cli.SendTransaction(ctx, signedTx); err != nil {
		return nil, err
	}
	return &BumpResult{NewTxHash: signedTx.Hash().Hex(), Nonce: origTx.Nonce(), NewTipCap: newTip, NewFeeCap: newFee}, nil
}
