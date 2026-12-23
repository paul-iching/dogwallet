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
	"github.com/ethereum/go-ethereum/crypto"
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
	if !common.IsHexAddress(toHex) || common.HexToAddress(toHex) == (common.Address{}) {
		return nil, errors.New("无效的收款地址格式")
	}
	if amountRaw == nil || amountRaw.Sign() <= 0 || amountRaw.BitLen() > 256 {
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
	if !common.IsHexAddress(tokenContractHex) || common.HexToAddress(tokenContractHex) == (common.Address{}) {
		return nil, errors.New("无效的代币合约地址")
	}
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
	privBytes, err := hex.DecodeString(strings.TrimPrefix(privHex, "0x"))
	if err != nil {
		return nil, err
	}
	defer clear(privBytes)
	ecdsaKey, err := crypto.ToECDSA(privBytes)
	if err != nil {
		return nil, err
	}
	fromAddr := crypto.PubkeyToAddress(ecdsaKey.PublicKey)
	if !common.IsHexAddress(tokenContractHex) || common.HexToAddress(tokenContractHex) == (common.Address{}) {
		return nil, errors.New("无效的代币合约地址")
	}
	contractAddr := common.HexToAddress(tokenContractHex)

	var res *ERC20TxReceiptResult
	err = s.pool.Execute(fmt.Sprintf("evm_%d", chainID), func(rpcURL string) error {
		cli, err := ethclient.DialContext(ctx, rpcURL)
		if err != nil {
			return err
		}
		defer cli.Close()
		actualID, err := cli.ChainID(ctx)
		if err != nil {
			return err
		}
		if actualID == nil || actualID.Cmp(new(big.Int).SetUint64(chainID)) != 0 {
			return errors.New("RPC ChainID 不匹配")
		}
		nonce, err := cli.PendingNonceAt(ctx, fromAddr)
		if err != nil {
			return err
		}
		estGas, err := cli.EstimateGas(ctx, ethereum.CallMsg{From: fromAddr, To: &contractAddr, Data: callData})
		if err != nil {
			return err
		}
		safeGas := estGas * 115 / 100
		tx := types.NewTx(&types.DynamicFeeTx{
			ChainID: new(big.Int).SetUint64(chainID), Nonce: nonce, GasTipCap: tipCapWei, GasFeeCap: feeCapWei,
			Gas: safeGas, To: &contractAddr, Value: big.NewInt(0), Data: callData,
		})
		signed, err := types.SignTx(tx, types.LatestSignerForChainID(new(big.Int).SetUint64(chainID)), ecdsaKey)
		if err != nil {
			return err
		}
		if err := cli.SendTransaction(ctx, signed); err != nil {
			return err
		}
		res = &ERC20TxReceiptResult{TxHash: signed.Hash().Hex(), Nonce: nonce, GasLimit: safeGas, CalldataHex: "0x" + hex.EncodeToString(callData)}
		return nil
	})
	return res, err
}
