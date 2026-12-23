package evm

import (
	"context"
	"errors"
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/ethclient"
)

type CallPreflight struct {
	ChainID  uint64
	Nonce    uint64
	GasLimit uint64
	Balance  *big.Int
	Summary  string
}

func (s *Service) PreflightCall(
	ctx context.Context,
	chainID uint64,
	fromHex, toHex string,
	value *big.Int,
	data []byte,
	tipCap, feeCap *big.Int,
) (*CallPreflight, error) {
	if err := validateETHSendInputs(chainID, toHex, value, data); err != nil {
		return nil, err
	}
	if !common.IsHexAddress(fromHex) || common.HexToAddress(fromHex) == (common.Address{}) {
		return nil, errors.New("无效的付款地址")
	}
	if tipCap == nil || feeCap == nil || tipCap.Sign() < 0 || feeCap.Cmp(tipCap) < 0 || feeCap.BitLen() > 256 {
		return nil, errors.New("无效 Gas 费率")
	}
	from := common.HexToAddress(fromHex)
	to := common.HexToAddress(toHex)
	var out *CallPreflight
	err := s.pool.Execute(fmt.Sprintf("evm_%d", chainID), func(rpcURL string) error {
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
		nonce, err := cli.PendingNonceAt(ctx, from)
		if err != nil {
			return err
		}
		bal, err := cli.BalanceAt(ctx, from, nil)
		if err != nil {
			return err
		}
		msg := ethereum.CallMsg{From: from, To: &to, Value: value, Data: data}
		if _, err := cli.CallContract(ctx, msg, nil); err != nil {
			return fmt.Errorf("eth_call 失败: %w", err)
		}
		est, err := cli.EstimateGas(ctx, msg)
		if err != nil {
			return err
		}
		if est < 21000 || est > 100000000 {
			return errors.New("Gas 估算超出范围")
		}
		gasLimit := est
		if len(data) > 0 {
			gasLimit = est * 115 / 100
		}
		need := new(big.Int).Mul(new(big.Int).SetUint64(gasLimit), feeCap)
		if value != nil {
			need = new(big.Int).Add(need, value)
		}
		if bal.Cmp(need) < 0 {
			return errors.New("原生币余额不足以支付转账和 Gas")
		}
		out = &CallPreflight{
			ChainID: chainID, Nonce: nonce, GasLimit: gasLimit, Balance: bal,
			Summary: fmt.Sprintf("eth_call 通过 · Gas %d · nonce %d · chainId %d", gasLimit, nonce, chainID),
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
