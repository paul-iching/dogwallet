package evm

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"strings"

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

func SpeedUpTransaction(ctx context.Context, cli ethTxClient, privHex, origTxHashHex string) (*BumpResult, error) {
	origHash := common.HexToHash(origTxHashHex)
	if _, err := cli.TransactionReceipt(ctx, origHash); err == nil {
		return nil, errors.New("交易已上链确认，无需加速")
	}

	origTx, isPending, err := cli.TransactionByHash(ctx, origHash)
	if err != nil {
		return nil, fmt.Errorf("未找到原始交易: %w", err)
	}
	if !isPending {
		return nil, errors.New("交易已上链确认，无需加速")
	}

	privBytes, err := hex.DecodeString(strings.TrimPrefix(privHex, "0x"))
	if err != nil {
		return nil, err
	}
	defer clear(privBytes)
	ecdsaKey, err := crypto.ToECDSA(privBytes)
	if err != nil {
		return nil, err
	}

	chainID, err := cli.ChainID(ctx)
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
	origHash := common.HexToHash(origTxHashHex)
	if _, err := cli.TransactionReceipt(ctx, origHash); err == nil {
		return nil, errors.New("交易已上链确认，无法取消")
	}

	origTx, isPending, err := cli.TransactionByHash(ctx, origHash)
	if err != nil {
		return nil, fmt.Errorf("未找到原始交易: %w", err)
	}
	if !isPending {
		return nil, errors.New("交易已上链确认，无法取消")
	}

	privBytes, err := hex.DecodeString(strings.TrimPrefix(privHex, "0x"))
	if err != nil {
		return nil, err
	}
	defer clear(privBytes)
	ecdsaKey, err := crypto.ToECDSA(privBytes)
	if err != nil {
		return nil, err
	}
	selfAddr := crypto.PubkeyToAddress(ecdsaKey.PublicKey)

	chainID, err := cli.ChainID(ctx)
	if err != nil {
		return nil, err
	}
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
