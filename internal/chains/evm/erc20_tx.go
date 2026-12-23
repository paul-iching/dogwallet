package evm

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"strings"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/ethclient"
)

const erc20WriteABIJSON = `[
  {"name":"transfer","type":"function","stateMutability":"nonpayable","inputs":[{"name":"to","type":"address"},{"name":"amount","type":"uint256"}],"outputs":[{"name":"","type":"bool"}]},
  {"name":"approve","type":"function","stateMutability":"nonpayable","inputs":[{"name":"spender","type":"address"},{"name":"amount","type":"uint256"}],"outputs":[{"name":"","type":"bool"}]}
]`

var parsedERC20WriteABI abi.ABI

func init() {
	parsedERC20WriteABI, _ = abi.JSON(strings.NewReader(erc20WriteABIJSON))
}

type ERC20PreviewResult struct {
	Method               string
	ContractAddress      string
	TargetAddress        string
	AmountRaw            *big.Int
	CalldataHex          string
	GasLimit             uint64
	L1DataFeeWei         *big.Int
	TotalEstimatedFeeWei *big.Int
	IntentSummary        string
}

type ERC20TxReceiptResult struct {
	TxHash      string
	Nonce       uint64
	GasLimit    uint64
	CalldataHex string
}

func EncodeERC20Transfer(toHex string, amountRaw *big.Int) ([]byte, error) {
	if !common.IsHexAddress(toHex) {
		return nil, errors.New("无效的收款地址格式")
	}
	if amountRaw == nil || amountRaw.Sign() <= 0 {
		return nil, errors.New("转账数量必须大于 0")
	}
	return parsedERC20WriteABI.Pack("transfer", common.HexToAddress(toHex), amountRaw)
}

func PreviewERC20Transfer(
	ctx context.Context,
	cli *ethclient.Client,
	fromHex, tokenContractHex, toHex string,
	amountRaw, feeCapWei *big.Int,
	isOPStack bool,
) (*ERC20PreviewResult, error) {
	callData, err := EncodeERC20Transfer(toHex, amountRaw)
	if err != nil {
		return nil, err
	}
	fromAddr := common.HexToAddress(fromHex)
	contractAddr := common.HexToAddress(tokenContractHex)
	msg := ethereum.CallMsg{From: fromAddr, To: &contractAddr, Value: big.NewInt(0), Data: callData}

	ret, err := cli.CallContract(ctx, msg, nil)
	if err != nil {
		return nil, fmt.Errorf("合约模拟执行失败: %w", err)
	}
	if len(ret) >= 32 && new(big.Int).SetBytes(ret[:32]).Sign() == 0 {
		return nil, errors.New("代币合约返回 false")
	}
	estGas, err := cli.EstimateGas(ctx, msg)
	if err != nil {
		return nil, err
	}
	safeGas := estGas * 115 / 100
	l1Fee := big.NewInt(0)
	if isOPStack {
		dummy := types.NewTx(&types.DynamicFeeTx{GasTipCap: big.NewInt(1e6), GasFeeCap: feeCapWei, Gas: safeGas, To: &contractAddr, Data: callData})
		if rlp, err := dummy.MarshalBinary(); err == nil {
			if fee, err := EstimateOPStackL1Fee(ctx, cli, rlp); err == nil {
				l1Fee = fee
			}
		}
	}
	total := new(big.Int).Add(new(big.Int).Mul(new(big.Int).SetUint64(safeGas), feeCapWei), l1Fee)
	return &ERC20PreviewResult{
		Method: "transfer", ContractAddress: contractAddr.Hex(), TargetAddress: common.HexToAddress(toHex).Hex(),
		AmountRaw: amountRaw, CalldataHex: "0x" + hex.EncodeToString(callData),
		GasLimit: safeGas, L1DataFeeWei: l1Fee, TotalEstimatedFeeWei: total,
		IntentSummary: fmt.Sprintf("转账代币至 %s", common.HexToAddress(toHex).Hex()),
	}, nil
}

func (s *Service) SendERC20Transfer(
	ctx context.Context,
	chainID uint64,
	privHex, tokenContractHex, toHex string,
	amountRaw, tipCapWei, feeCapWei *big.Int,
) (*ERC20TxReceiptResult, error) {
	callData, err := EncodeERC20Transfer(toHex, amountRaw)
	if err != nil {
		return nil, err
	}
	if !common.IsHexAddress(tokenContractHex) {
		return nil, errors.New("无效代币合约地址")
	}
	var result *ERC20TxReceiptResult
	hash, err := s.SignAndSendETH(ctx, chainID, privHex, tokenContractHex, big.NewInt(0), tipCapWei, feeCapWei, callData, func(hash string, nonce, gasLimit uint64) error {
		result = &ERC20TxReceiptResult{TxHash: hash, Nonce: nonce, GasLimit: gasLimit, CalldataHex: "0x" + hex.EncodeToString(callData)}
		return nil
	})
	if hash == "" {
		return nil, err
	}
	return result, err
}
