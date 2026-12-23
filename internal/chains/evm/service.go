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
	dial  func(context.Context, string) (*ethclient.Client, error)
}

func NewService(pool *infra.RPCPool, cache *infra.CacheDB) *Service {
	return &Service{pool: pool, cache: cache, dial: ethclient.DialContext}
}

func (s *Service) AddCustomChain(ctx context.Context, name, rpcURL, symbol, explorer string, isOPStack bool) (*model.ChainConfig, error) {
	rpcURL = strings.TrimSpace(rpcURL)
	u, err := url.Parse(rpcURL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return nil, errors.New("请使用有效的 HTTPS RPC 地址")
	}
	name = strings.TrimSpace(name)
	symbol = strings.TrimSpace(symbol)
	if name == "" || len([]rune(name)) > 40 || strings.IndexFunc(name, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 || len(symbol) > 16 || strings.IndexFunc(symbol, func(r rune) bool { return r > 127 || !unicode.IsLetter(r) && !unicode.IsDigit(r) }) >= 0 {
		return nil, errors.New("网络名称或币种符号无效")
	}
	cli, err := s.dial(ctx, rpcURL)
	if err != nil {
		return nil, errors.New("连接 RPC 失败")
	}
	defer cli.Close()

	cid, err := cli.ChainID(ctx)
	if err != nil {
		return nil, errors.New("获取 ChainID 失败")
	}
	if cid == nil || !cid.IsInt64() || cid.Sign() <= 0 {
		return nil, errors.New("无效的网络 ID")
	}
	if strings.TrimSpace(symbol) == "" {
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

func (s *Service) SignAndSendETH(
	ctx context.Context,
	chainID uint64,
	privHex, toHex string,
	amountWei, tipCap, feeCap *big.Int,
	data []byte,
	beforeBroadcast ...func(hash string, nonce, gasLimit uint64) error,
) (string, error) {
	if amountWei == nil || amountWei.Sign() < 0 || (len(data) == 0 && amountWei.Sign() == 0) || amountWei.BitLen() > 256 {
		return "", errors.New("无效转账金额")
	}
	if chainID == 0 || !common.IsHexAddress(toHex) || common.HexToAddress(toHex) == (common.Address{}) {
		return "", errors.New("无效的收款地址")
	}
	privBytes, err := hex.DecodeString(strings.TrimPrefix(privHex, "0x"))
	if err != nil {
		return "", err
	}
	defer clear(privBytes)

	ecdsaKey, err := crypto.ToECDSA(privBytes)
	if err != nil {
		return "", err
	}
	fromAddr := crypto.PubkeyToAddress(ecdsaKey.PublicKey)
	toAddr := common.HexToAddress(toHex)

	var signedTx *types.Transaction
	var txHash string
	var prepareErr error
	err = s.pool.Execute(fmt.Sprintf("evm_%d", chainID), func(rpcURL string) error {
		cli, err := s.dial(ctx, rpcURL)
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
		if prepareErr != nil {
			return prepareErr
		}
		if signedTx != nil {
			return cli.SendTransaction(ctx, signedTx)
		}
		// Fees are supplied by the caller, or estimated from the current network.
		tip, cap := tipCap, feeCap
		if tip == nil || cap == nil {
			tip, err = cli.SuggestGasTipCap(ctx)
			if err != nil {
				return err
			}
			header, err := cli.HeaderByNumber(ctx, nil)
			if err != nil {
				return err
			}
			if header == nil || tip == nil || header.BaseFee == nil || header.BaseFee.Sign() < 0 {
				return errors.New("网络不支持 EIP-1559")
			}
			cap = new(big.Int).Add(new(big.Int).Mul(header.BaseFee, big.NewInt(2)), tip)
		}
		if tip == nil || cap == nil || cap.BitLen() > 256 || tip.Sign() < 0 || cap.Cmp(tip) < 0 {
			return errors.New("无效 Gas 费率")
		}
		nonce, err := cli.PendingNonceAt(ctx, fromAddr)
		if err != nil {
			return err
		}
		gasLimit := uint64(21000)
		{
			est, estErr := cli.EstimateGas(ctx, ethereum.CallMsg{From: fromAddr, To: &toAddr, Value: amountWei, Data: data})
			if estErr != nil {
				return estErr
			}
			if est < 21000 || est > 100000000 {
				return errors.New("Gas 估算超出范围")
			}
			gasLimit = est * 115 / 100
		}

		tx := types.NewTx(&types.DynamicFeeTx{
			ChainID:   new(big.Int).SetUint64(chainID),
			Nonce:     nonce,
			GasTipCap: tip,
			GasFeeCap: cap,
			Gas:       gasLimit,
			To:        &toAddr,
			Value:     amountWei,
			Data:      data,
		})
		signedTx, err = types.SignTx(tx, types.LatestSignerForChainID(new(big.Int).SetUint64(chainID)), ecdsaKey)
		if err != nil {
			return err
		}
		txHash = signedTx.Hash().Hex()
		for _, persist := range beforeBroadcast {
			if prepareErr = persist(txHash, nonce, gasLimit); prepareErr != nil {
				return prepareErr
			}
		}
		return cli.SendTransaction(ctx, signedTx)
	})
	if prepareErr != nil {
		return "", prepareErr
	}
	return txHash, err
}
