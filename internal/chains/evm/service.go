package evm

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"net/url"
	"strings"
	"unicode"

	"dogwallet/internal/infra"
	"dogwallet/internal/model"
	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"
)

var opStackGasPriceOracle = common.HexToAddress("0x420000000000000000000000000000000000000F")

type Service struct {
	pool  *infra.RPCPool
	cache *infra.CacheDB
}

func NewService(pool *infra.RPCPool, cache *infra.CacheDB) *Service {
	return &Service{pool: pool, cache: cache}
}

func validateHTTPSRPCURL(rpcURL string) error {
	u, err := url.Parse(strings.TrimSpace(rpcURL))
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return errors.New("请使用有效的 HTTPS RPC 地址")
	}
	return nil
}

func validateETHSendInputs(chainID uint64, toHex string, amountWei *big.Int, data []byte) error {
	if amountWei == nil || amountWei.Sign() < 0 || (len(data) == 0 && amountWei.Sign() == 0) || amountWei.BitLen() > 256 {
		return errors.New("无效转账金额")
	}
	if chainID == 0 || !common.IsHexAddress(toHex) || common.HexToAddress(toHex) == (common.Address{}) {
		return errors.New("无效的收款地址")
	}
	return nil
}

func (s *Service) AddCustomChain(ctx context.Context, name, rpcURL, symbol, explorer string, isOPStack bool) (*model.ChainConfig, error) {
	rpcURL = strings.TrimSpace(rpcURL)
	if err := validateHTTPSRPCURL(rpcURL); err != nil {
		return nil, err
	}
	name = strings.TrimSpace(name)
	symbol = strings.TrimSpace(symbol)
	if name == "" || len([]rune(name)) > 40 || strings.IndexFunc(name, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 || len(symbol) > 16 || strings.IndexFunc(symbol, func(r rune) bool { return r > 127 || !unicode.IsLetter(r) && !unicode.IsDigit(r) }) >= 0 {
		return nil, errors.New("网络名称或币种符号无效")
	}
	cli, err := ethclient.DialContext(ctx, rpcURL)
	if err != nil {
		return nil, fmt.Errorf("连接 RPC 失败: %w", err)
	}
	defer cli.Close()

	cid, err := cli.ChainID(ctx)
	if err != nil {
		return nil, fmt.Errorf("获取 ChainID 失败: %w", err)
	}
	if cid == nil || !cid.IsInt64() || cid.Sign() <= 0 {
		return nil, errors.New("无效的网络 ID")
	}
	if symbol == "" {
		symbol = "ETH"
	}
	cfg := model.ChainConfig{
		ChainID:      cid.Uint64(),
		Name:         strings.TrimSpace(name),
		RPCURLs:      []string{rpcURL},
		NativeSymbol: strings.ToUpper(strings.TrimSpace(symbol)),
		Decimals:     18,
		ExplorerURL:  strings.TrimSpace(explorer),
		IsEIP1559:    true,
		IsOPStack:    isOPStack,
		IsEnabled:    true,
	}
	if err := s.cache.SaveChain(cfg); err != nil {
		return nil, err
	}
	s.pool.RegisterEndpoints(fmt.Sprintf("evm_%d", cfg.ChainID), cfg.RPCURLs)
	return &cfg, nil
}

func EstimateOPStackL1Fee(ctx context.Context, cli *ethclient.Client, rlpTx []byte) (*big.Int, error) {
	// getL1Fee(bytes) selector: 0x49948e0e
	selector := common.FromHex("0x49948e0e")
	offset := common.LeftPadBytes(big.NewInt(32).Bytes(), 32)
	length := common.LeftPadBytes(big.NewInt(int64(len(rlpTx))).Bytes(), 32)
	paddedLen := ((len(rlpTx) + 31) / 32) * 32
	paddedData := make([]byte, paddedLen)
	copy(paddedData, rlpTx)

	callData := make([]byte, 0, 4+64+paddedLen)
	callData = append(callData, selector...)
	callData = append(callData, offset...)
	callData = append(callData, length...)
	callData = append(callData, paddedData...)

	out, err := cli.CallContract(ctx, ethereum.CallMsg{To: &opStackGasPriceOracle, Data: callData}, nil)
	if err != nil || len(out) < 32 {
		return big.NewInt(0), err
	}
	return new(big.Int).SetBytes(out[:32]), nil
}

type SignedETHTx struct {
	Tx    *types.Transaction
	Hash  string
	Nonce uint64
	From  common.Address
	Gas   uint64
}

func (s *Service) SignETH(
	ctx context.Context,
	chainID uint64,
	privHex, toHex string,
	amountWei, tipCap, feeCap *big.Int,
	data []byte,
	gasCap uint64,
) (*SignedETHTx, error) {
	if err := validateETHSendInputs(chainID, toHex, amountWei, data); err != nil {
		return nil, err
	}
	if tipCap == nil || feeCap == nil || tipCap.Sign() < 0 || feeCap.Cmp(tipCap) < 0 || feeCap.BitLen() > 256 {
		return nil, errors.New("无效 Gas 费率")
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
	toAddr := common.HexToAddress(toHex)

	var signed *SignedETHTx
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
		est, estErr := cli.EstimateGas(ctx, ethereum.CallMsg{From: fromAddr, To: &toAddr, Value: amountWei, Data: data})
		if estErr != nil {
			return estErr
		}
		if est < 21000 || est > 100000000 {
			return errors.New("Gas 估算超出范围")
		}
		gasLimit := est
		if len(data) > 0 {
			gasLimit = est * 115 / 100
		}
		if gasCap > 0 && gasLimit > gasCap {
			return errors.New("Gas 超过预检上限，已停止广播")
		}

		tx := types.NewTx(&types.DynamicFeeTx{
			ChainID:   new(big.Int).SetUint64(chainID),
			Nonce:     nonce,
			GasTipCap: tipCap,
			GasFeeCap: feeCap,
			Gas:       gasLimit,
			To:        &toAddr,
			Value:     amountWei,
			Data:      data,
		})
		signedTx, err := types.SignTx(tx, types.LatestSignerForChainID(new(big.Int).SetUint64(chainID)), ecdsaKey)
		if err != nil {
			return err
		}
		signed = &SignedETHTx{Tx: signedTx, Hash: signedTx.Hash().Hex(), Nonce: nonce, From: fromAddr, Gas: gasLimit}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return signed, nil
}

func (s *Service) BroadcastSignedTx(ctx context.Context, chainID uint64, tx *types.Transaction) error {
	if tx == nil {
		return errors.New("缺少已签名交易")
	}
	return s.pool.Execute(fmt.Sprintf("evm_%d", chainID), func(rpcURL string) error {
		cli, err := ethclient.DialContext(ctx, rpcURL)
		if err != nil {
			return err
		}
		defer cli.Close()
		return cli.SendTransaction(ctx, tx)
	})
}

func (s *Service) SignAndSendETH(
	ctx context.Context,
	chainID uint64,
	privHex, toHex string,
	amountWei, tipCap, feeCap *big.Int,
	data []byte,
) (string, error) {
	signed, err := s.SignETH(ctx, chainID, privHex, toHex, amountWei, tipCap, feeCap, data, 0)
	if err != nil {
		return "", err
	}
	if err := s.BroadcastSignedTx(ctx, chainID, signed.Tx); err != nil {
		return "", err
	}
	return signed.Hash, nil
}

func (s *Service) SignAndSendERC20(
	ctx context.Context,
	chainID uint64,
	privHex, tokenHex, toHex string,
	amount *big.Int,
	tipCap, feeCap *big.Int,
) (string, error) {
	if !common.IsHexAddress(tokenHex) || !common.IsHexAddress(toHex) || common.HexToAddress(tokenHex) == (common.Address{}) || common.HexToAddress(toHex) == (common.Address{}) {
		return "", errors.New("无效的代币或收款地址")
	}
	if amount == nil || amount.Sign() <= 0 || amount.BitLen() > 256 {
		return "", errors.New("转账数量必须大于 0")
	}
	to := common.HexToAddress(toHex)
	data := make([]byte, 68)
	copy(data[0:4], []byte{0xa9, 0x05, 0x9c, 0xbb})
	copy(data[16:36], to.Bytes())
	amount.FillBytes(data[36:68])
	return s.SignAndSendETH(ctx, chainID, privHex, tokenHex, big.NewInt(0), tipCap, feeCap, data)
}
