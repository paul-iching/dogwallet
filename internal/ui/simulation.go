package ui

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"time"

	"dogwallet/internal/bitcoin"
	"dogwallet/internal/chains/btc"
	"dogwallet/internal/chains/evm"
	"dogwallet/internal/chains/sol"
	"dogwallet/internal/holdings"
	"dogwallet/internal/model"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/ethclient"
)

type simulation struct {
	summary, fee      string
	contractRecipient bool
	nonce             uint64
	nonceChecked      bool
	expires           time.Time
	gas               uint64
	tip, cap          *big.Int
	data              []byte
	selection         *btc.CoinSelectionResult
	legacyVerified    bool
	plan              *sol.Plan
}

func (a *WalletApp) startTokenSend(t holdings.Token) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.Unlocked || a.Page != "assets" || a.ActiveAccount.Type == model.AccountWatchOnly || a.SendState.Submitting {
		return
	}
	for _, n := range a.networksLocked(a.ActiveAccount) {
		if n.key != t.Network || n.family == "BTC" {
			continue
		}
		if n.family == "ETH" {
			a.ActiveChainID = n.id
		}
		a.networkKey = n.key
		a.ReceiveChain = n.family
		a.ChartSymbol = n.symbol
		a.SendState = SendFormState{Chain: n.family, AssetSymbol: t.Symbol, TokenContract: t.Contract, TokenDecimals: t.Decimals}
		a.Page = "send"
		a.GlobalToast = ""
		return
	}
}

func (a *WalletApp) cancelPreviewLocked() {
	if a.cancelPreview != nil {
		a.cancelPreview()
		a.cancelPreview = nil
	}
}

func (a *WalletApp) simulateReview(r *review, acc model.AccountMeta) {
	a.mu.Lock()
	if !a.Unlocked || a.Page != "send" || a.SendState.review != r || a.SendState.checking || a.SendState.Submitting {
		a.mu.Unlock()
		return
	}
	a.SendState.acknowledged = false
	a.SendState.checking = true
	a.SendState.ErrorMsg = ""
	a.SendState.PasswordInput = ""
	a.SendState.quote = nil
	a.cancelPreviewLocked()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	a.cancelPreview = cancel
	a.mu.Unlock()
	go func() {
		defer cancel()
		q, err := a.preview(ctx, r, acc)
		a.mu.Lock()
		if a.Unlocked && a.Page == "send" && a.ActiveAccount.ID == r.account && a.SendState.review == r {
			a.cancelPreview = nil
			a.SendState.checking = false
			if err != nil {
				a.SendState.ErrorMsg = err.Error()
			} else {
				q.expires = time.Now().Add(45 * time.Second)
				a.SendState.quote = q
			}
		}
		a.mu.Unlock()
		a.triggerRender()
	}()
}

func (a *WalletApp) preview(ctx context.Context, r *review, acc model.AccountMeta) (*simulation, error) {
	if a.rpcPool == nil || acc.Type == model.AccountWatchOnly {
		return nil, errors.New("当前账户或节点不可用")
	}
	amount, ok := new(big.Int).SetString(r.raw, 10)
	if !ok || amount.Sign() <= 0 {
		return nil, errors.New("无效金额")
	}
	switch r.chain {
	case "ETH":
		return a.previewEVM(ctx, r, acc.Addresses.ETH, amount)
	case "SOL":
		p, e := a.solSvc.Prepare(ctx, acc.Addresses.SOL, r.contract, r.address, amount.Uint64(), r.decimals, 5000)
		if e != nil {
			return nil, e
		}
		msg := "Solana 模拟通过"
		if p.CreatesAccount {
			msg += " · 将创建收款代币账户，另需支付租金"
		}
		if p.TokenFee > 0 {
			msg += fmt.Sprintf(" · 代币手续费 %d，预计到账 %d（最小单位）", p.TokenFee, amount.Uint64()-p.TokenFee)
		}
		return &simulation{plan: p, summary: msg, fee: fmt.Sprintf("%d lamports", p.Fee)}, nil
	case "BTC":
		if !amount.IsInt64() || amount.Int64() < 546 || amount.Int64() > 21_000_000*100_000_000 {
			return nil, errors.New("BTC 金额超出钱包允许范围")
		}
		format, owned := acc.Bitcoin.Find(r.source)
		if !owned || r.source != acc.Addresses.BTC || a.btcCli == nil {
			return nil, errors.New("付款地址与账户不匹配")
		}
		us, e := a.btcCli.GetAddressUTXOs(ctx, r.source, true)
		if e != nil {
			return nil, e
		}
		const rate = 20
		sel, e := btc.SelectCoinsForAddress(us, amount.Int64(), rate, r.source, r.address)
		if e != nil {
			return nil, e
		}
		// A legacy input's value is not covered by its signature; prove it
		// before showing the fee for approval. The approved outpoint/value
		// pair must still be present in the fresh UTXO set at submission.
		if format == bitcoin.Legacy {
			if e = a.btcCli.VerifyLegacyInputs(ctx, r.source, sel.Selected); e != nil {
				return nil, e
			}
		}
		return &simulation{selection: sel, legacyVerified: format == bitcoin.Legacy, summary: fmt.Sprintf("本地选币预检 · %d 个已确认输入 · 找零 %d sat · %d sat/vB", len(sel.Selected), sel.ChangeSats, rate), fee: fmt.Sprintf("%d sat", sel.FeeSats)}, nil
	}
	return nil, errors.New("不支持的网络")
}

func (a *WalletApp) previewEVM(ctx context.Context, r *review, owner string, amount *big.Int) (*simulation, error) {
	var result *simulation
	var rejected error
	err := a.rpcPool.Execute(fmt.Sprintf("evm_%d", r.chainID), func(url string) error {
		cli, e := ethclient.DialContext(ctx, url)
		if e != nil {
			return e
		}
		defer cli.Close()
		id, e := cli.ChainID(ctx)
		if e != nil || id == nil || !id.IsUint64() || id.Uint64() != r.chainID {
			return errors.New("无法核对链 ID")
		}
		result, rejected = checkEVM(ctx, cli, r, owner, amount)
		if rejected == nil {
			nonce, e := cli.PendingNonceAt(ctx, common.HexToAddress(owner))
			if e != nil {
				return e
			}
			result.nonce, result.nonceChecked = nonce, true
		}
		// A rejected transaction should not trip the shared endpoint circuit breaker.
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, rejected
}

type evmReader interface {
	ChainID(context.Context) (*big.Int, error)
	CallContract(context.Context, ethereum.CallMsg, *big.Int) ([]byte, error)
	CodeAt(context.Context, common.Address, *big.Int) ([]byte, error)
	EstimateGas(context.Context, ethereum.CallMsg) (uint64, error)
	SuggestGasTipCap(context.Context) (*big.Int, error)
	HeaderByNumber(context.Context, *big.Int) (*types.Header, error)
	BalanceAt(context.Context, common.Address, *big.Int) (*big.Int, error)
}

func checkEVM(ctx context.Context, cli evmReader, r *review, owner string, amount *big.Int) (*simulation, error) {
	from, to := common.HexToAddress(owner), common.HexToAddress(r.address)
	if !common.IsHexAddress(owner) || !common.IsHexAddress(r.address) || to == (common.Address{}) {
		return nil, errors.New("无效账户或零地址")
	}
	q := &simulation{summary: "EVM 调用模拟通过"}
	if from == to {
		q.summary += " · 收款地址是当前账户"
	}
	code, e := cli.CodeAt(ctx, to, nil)
	if e != nil {
		return nil, e
	}
	if len(code) > 0 {
		q.contractRecipient = true
	}
	value := amount
	if r.contract != "" {
		if !common.IsHexAddress(r.contract) || common.HexToAddress(r.contract) == to {
			return nil, errors.New("不能向代币合约本身转账")
		}
		to = common.HexToAddress(r.contract)
		_, bal, d, e := holdings.ReadERC(ctx, cli, r.chainID, from, to)
		if e != nil || d != r.decimals {
			return nil, errors.New("无法验证合约或代币精度已变化")
		}
		raw, e := parseUnits(bal, "ETH", int(d))
		if e != nil {
			return nil, errors.New("代币余额不足")
		}
		available, _ := new(big.Int).SetString(raw, 10)
		if available.Cmp(amount) < 0 {
			return nil, errors.New("代币余额不足")
		}
		q.data, e = evm.EncodeERC20Transfer(r.address, amount)
		if e != nil {
			return nil, e
		}
		value = new(big.Int)
	}
	msg := ethereum.CallMsg{From: from, To: &to, Value: value, Data: q.data}
	out, e := cli.CallContract(ctx, msg, nil)
	if e != nil {
		return nil, fmt.Errorf("调用模拟失败: %w", e)
	}
	if len(q.data) > 0 && len(out) > 0 && (len(out) != 32 || new(big.Int).SetBytes(out).Cmp(big.NewInt(1)) != 0) {
		return nil, errors.New("代币合约未返回成功")
	}
	gas, e := cli.EstimateGas(ctx, msg)
	if e != nil || gas < 21000 || gas > 100000000 {
		return nil, errors.New("Gas 估算失败或超出范围")
	}
	q.gas = gas * 115 / 100
	q.tip, e = cli.SuggestGasTipCap(ctx)
	if e != nil {
		return nil, e
	}
	h, e := cli.HeaderByNumber(ctx, nil)
	if e != nil || h == nil || h.BaseFee == nil {
		return nil, errors.New("无法获取 EIP-1559 费率")
	}
	if q.tip == nil || q.tip.Sign() < 0 || h.BaseFee.Sign() < 0 {
		return nil, errors.New("无效的手续费报价")
	}
	q.cap = new(big.Int).Add(new(big.Int).Lsh(h.BaseFee, 1), q.tip)
	fee := new(big.Int).Mul(new(big.Int).SetUint64(q.gas), q.cap)
	bal, e := cli.BalanceAt(ctx, from, nil)
	if e != nil {
		return nil, e
	}
	if bal == nil || q.cap.BitLen() > 256 || bal.Cmp(new(big.Int).Add(fee, value)) < 0 {
		return nil, errors.New("原生币余额不足以覆盖金额和 Gas")
	}
	q.fee = fmt.Sprintf("Gas 上限 %d · %s wei（不含额外 L1 费用）", q.gas, fee)
	return q, nil
}
