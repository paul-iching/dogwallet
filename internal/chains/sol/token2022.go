package sol

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"math/big"

	"dogwallet/internal/infra"

	"github.com/gagliardetto/solana-go"
	computebudget "github.com/gagliardetto/solana-go/programs/compute-budget"
	"github.com/gagliardetto/solana-go/programs/system"
	"github.com/gagliardetto/solana-go/programs/token"
	"github.com/gagliardetto/solana-go/rpc"
)

var Token2022ProgramID = solana.MustPublicKeyFromBase58("TokenzQdBNbLqP5VEhdkAS6EPFLC1PHnBqCXEpPxuEb")

type Service struct {
	pool   *infra.RPCPool
	client func(string) *rpc.Client
}

func NewService(pool *infra.RPCPool) *Service {
	return &Service{pool: pool, client: rpc.New}
}

func parseToken2022Fee(mintData []byte) (bps uint16, maxFee uint64, ok bool) {
	return parseToken2022FeeAtEpoch(mintData, ^uint64(0))
}

func parseToken2022FeeAtEpoch(mintData []byte, epoch uint64) (bps uint16, maxFee uint64, ok bool) {
	if len(mintData) < 170 || mintData[165] != 1 {
		return 0, 0, false
	}
	offset := 166
	for offset+4 <= len(mintData) {
		extType := binary.LittleEndian.Uint16(mintData[offset : offset+2])
		extLen := int(binary.LittleEndian.Uint16(mintData[offset+2 : offset+4]))
		offset += 4
		if extType == 0 || offset+extLen > len(mintData) {
			break
		}
		if extType == 1 && extLen >= 108 {
			if epoch < binary.LittleEndian.Uint64(mintData[offset+90:offset+98]) {
				return binary.LittleEndian.Uint16(mintData[offset+88 : offset+90]), binary.LittleEndian.Uint64(mintData[offset+80 : offset+88]), true
			}
			newerMax := binary.LittleEndian.Uint64(mintData[offset+98 : offset+106])
			newerBps := binary.LittleEndian.Uint16(mintData[offset+106 : offset+108])
			return newerBps, newerMax, true
		}
		offset += extLen
	}
	return 0, 0, false
}

// Plan keeps the exact simulated message, including its recent blockhash.
type Plan struct {
	tx             *solana.Transaction
	payer          solana.PublicKey
	Fee, TokenFee  uint64
	CreatesAccount bool
}

func tokenInstructions(ctx context.Context, client *rpc.Client, sender, mintPub, recipientPub solana.PublicKey, amount uint64, decimals uint8) ([]solana.Instruction, uint64, error) {
	var ixs []solana.Instruction
	var feeApplied uint64
	mintAcct, err := client.GetAccountInfo(ctx, mintPub)
	if err != nil || mintAcct == nil || mintAcct.Value == nil {
		return nil, 0, errors.New("无法读取 Mint 账户信息")
	}
	if mintAcct.Value.Data == nil {
		return nil, 0, errors.New("空 Mint 数据")
	}
	rawMint := mintAcct.Value.Data.GetBinary()
	if len(rawMint) < 82 || rawMint[44] != decimals || rawMint[45] != 1 {
		return nil, 0, errors.New("Mint 精度或初始化状态不匹配")
	}
	tokenProg := solana.TokenProgramID
	is2022 := mintAcct.Value.Owner.Equals(Token2022ProgramID)
	if is2022 {
		tokenProg = Token2022ProgramID
	}

	if !is2022 && !mintAcct.Value.Owner.Equals(solana.TokenProgramID) {
		return nil, 0, errors.New("Mint owner 无效")
	}
	srcATA, _, err := findAssociatedTokenAddress(sender, mintPub, tokenProg)
	if err != nil {
		return nil, 0, err
	}
	dstATA, _, err := findAssociatedTokenAddress(recipientPub, mintPub, tokenProg)
	if err != nil {
		return nil, 0, err
	}

	if _, err := client.GetAccountInfo(ctx, dstATA); err != nil {
		if !errors.Is(err, rpc.ErrNotFound) {
			return nil, 0, err
		}
		createIx := solana.NewInstruction(solana.SPLAssociatedTokenAccountProgramID, solana.AccountMetaSlice{
			solana.Meta(sender).SIGNER().WRITE(), solana.Meta(dstATA).WRITE(), solana.Meta(recipientPub), solana.Meta(mintPub), solana.Meta(solana.SystemProgramID), solana.Meta(tokenProg),
		}, []byte{1})
		ixs = append(ixs, createIx)
	}

	if is2022 {
		mintData := mintAcct.Value.Data.GetBinary()
		bps, maxFee, hasFee := parseToken2022Fee(mintData)
		if hasFee {
			epoch, err := client.GetEpochInfo(ctx, rpc.CommitmentFinalized)
			if err != nil {
				return nil, 0, err
			}
			if epoch == nil {
				return nil, 0, errors.New("无法读取当前 epoch")
			}
			bps, maxFee, _ = parseToken2022FeeAtEpoch(mintData, epoch.Epoch)
			if bps > 10000 {
				return nil, 0, errors.New("无效 Token-2022 费率")
			}
		}
		if hasFee && bps > 0 {
			num := new(big.Int).Mul(new(big.Int).SetUint64(amount), big.NewInt(int64(bps)))
			num.Add(num, big.NewInt(9999))
			calcFee := new(big.Int).Div(num, big.NewInt(10000)).Uint64()
			if calcFee > maxFee {
				calcFee = maxFee
			}
			feeApplied = calcFee
		}
		data := make([]byte, 19)
		data[0] = 26
		data[1] = 1
		if !hasFee {
			data = make([]byte, 10)
			data[0] = 12
			binary.LittleEndian.PutUint64(data[1:9], amount)
			data[9] = decimals
		} else {
			binary.LittleEndian.PutUint64(data[2:10], amount)
			data[10] = decimals
			binary.LittleEndian.PutUint64(data[11:19], feeApplied)
		}
		ixs = append(ixs, solana.NewInstruction(Token2022ProgramID, solana.AccountMetaSlice{
			solana.Meta(srcATA).WRITE(), solana.Meta(mintPub), solana.Meta(dstATA).WRITE(), solana.Meta(sender).SIGNER(),
		}, data))
	} else {
		ixs = append(ixs, token.NewTransferCheckedInstruction(amount, decimals, srcATA, mintPub, dstATA, sender, nil).Build())
	}

	return ixs, feeApplied, nil
}
func simulate(ctx context.Context, client *rpc.Client, tx *solana.Transaction) error {
	result, err := client.SimulateTransaction(ctx, tx)
	if err != nil {
		return err
	}
	if result == nil || result.Value == nil || result.Value.Err != nil {
		return errors.New("Solana 模拟失败，请核对账户、可用余额、代币限制和 SOL 费用")
	}
	return nil
}

func networkFee(ctx context.Context, client *rpc.Client, tx *solana.Transaction) (uint64, error) {
	data, e := tx.Message.MarshalBinary()
	if e != nil {
		return 0, e
	}
	quote, e := client.GetFeeForMessage(ctx, base64.StdEncoding.EncodeToString(data), rpc.CommitmentConfirmed)
	if e != nil || quote == nil || quote.Value == nil || *quote.Value == 0 {
		return 0, errors.New("无法确认网络费")
	}
	return *quote.Value, nil
}

func (s *Service) Prepare(ctx context.Context, from, mint, to string, amount uint64, decimals uint8, priorityMicroLamports uint64) (*Plan, error) {
	sender, err := solana.PublicKeyFromBase58(from)
	if err != nil {
		return nil, err
	}
	recipient, err := solana.PublicKeyFromBase58(to)
	if err != nil || recipient.IsZero() || amount == 0 {
		return nil, errors.New("无效的收款地址或金额")
	}
	var plan *Plan
	err = s.pool.Execute("sol_mainnet", func(url string) error {
		client := s.client(url)
		defer client.Close()
		if e := infra.RequireSolanaMainnet(ctx, client); e != nil {
			return e
		}
		var ixs []solana.Instruction
		var fee uint64
		if mint == "" {

			if priorityMicroLamports > 0 {
				ixs = append(ixs,
					computebudget.NewSetComputeUnitLimitInstruction(200_000).Build(),
					computebudget.NewSetComputeUnitPriceInstruction(priorityMicroLamports).Build(),
				)
			}
			ixs = append(ixs, system.NewTransferInstruction(amount, sender, recipient).Build())

		} else {
			pub, e := solana.PublicKeyFromBase58(mint)
			if e != nil {
				return e
			}
			ixs, fee, e = tokenInstructions(ctx, client, sender, pub, recipient, amount, decimals)
			if e != nil {
				return e
			}
			if fee >= amount {
				return errors.New("扣除转账费后到账量为零")
			}
		}
		bh, e := client.GetLatestBlockhash(ctx, rpc.CommitmentFinalized)
		if e != nil || bh == nil || bh.Value == nil {
			return errors.New("获取 blockhash 失败")
		}
		tx, e := solana.NewTransaction(ixs, bh.Value.Blockhash, solana.TransactionPayer(sender))
		if e != nil {
			return e
		}
		tx.Signatures = make([]solana.Signature, 1)
		if e = simulate(ctx, client, tx); e != nil {
			return e
		}
		networkCost, e := networkFee(ctx, client, tx)
		if e != nil {
			return e
		}
		plan = &Plan{tx: tx, payer: sender, Fee: networkCost, TokenFee: fee, CreatesAccount: mint != "" && len(ixs) > 1}
		return nil
	})
	return plan, err
}

func (s *Service) Submit(ctx context.Context, p *Plan, priv string, persist ...func(string) error) (string, error) {
	key, err := solana.PrivateKeyFromBase58(priv)
	if err != nil {
		return "", err
	}
	defer clear(key)
	if p == nil || p.tx == nil || key.PublicKey() != p.payer {
		return "", errors.New("签名账户与模拟不一致")
	}
	tx := *p.tx
	tx.Signatures = nil
	if _, err = tx.Sign(func(k solana.PublicKey) *solana.PrivateKey {
		if k == p.payer {
			return &key
		}
		return nil
	}); err != nil {
		return "", err
	}
	sig := tx.Signatures[0]
	saved := false
	var saveErr error
	err = s.pool.Execute("sol_mainnet", func(url string) error {
		if saveErr != nil {
			return saveErr
		}
		client := s.client(url)
		defer client.Close()
		if e := infra.RequireSolanaMainnet(ctx, client); e != nil {
			return e
		}
		if !saved {
			if e := simulate(ctx, client, p.tx); e != nil {
				return e
			}
			fee, e := networkFee(ctx, client, p.tx)
			if e != nil || fee != p.Fee {
				return errors.New("网络费已变化或预检已过期，请重新模拟")
			}
			for _, fn := range persist {
				if saveErr = fn(sig.String()); saveErr != nil {
					return saveErr
				}
			}
			saved = true
		}
		got, e := client.SendTransaction(ctx, &tx)
		if e == nil && got != sig {
			return errors.New("节点返回的签名不一致")
		}
		return e
	})
	if !saved {
		return "", err
	}
	return sig.String(), err
}

func (s *Service) transfer(ctx context.Context, priv, mint, to string, amount uint64, d uint8, priority uint64, persist ...func(string) error) (string, uint64, error) {
	key, e := solana.PrivateKeyFromBase58(priv)
	if e != nil {
		return "", 0, e
	}
	payer := key.PublicKey().String()
	clear(key)
	p, e := s.Prepare(ctx, payer, mint, to, amount, d, priority)
	if e != nil {
		return "", 0, e
	}
	sig, e := s.Submit(ctx, p, priv, persist...)
	return sig, p.TokenFee, e
}
func (s *Service) TransferNativeSOL(ctx context.Context, priv, to string, amount, priority uint64, persist ...func(string) error) (string, error) {
	hash, _, err := s.transfer(ctx, priv, "", to, amount, 9, priority, persist...)
	return hash, err
}
func (s *Service) TransferSPLOrToken2022(ctx context.Context, priv, mint, to string, amount uint64, d uint8) (string, uint64, error) {
	if mint == "" {
		return "", 0, errors.New("Mint 不能为空")
	}
	return s.transfer(ctx, priv, mint, to, amount, d, 0)
}
func findAssociatedTokenAddress(wallet, mint, program solana.PublicKey) (solana.PublicKey, uint8, error) {
	return solana.FindProgramAddress([][]byte{wallet[:], program[:], mint[:]}, solana.SPLAssociatedTokenAccountProgramID)
}

func (s *Service) GetBalance(ctx context.Context, address string) (uint64, error) {
	pub, err := solana.PublicKeyFromBase58(address)
	if err != nil {
		return 0, err
	}
	var balance uint64
	err = s.pool.Execute("sol_mainnet", func(url string) error {
		result, err := rpc.New(url).GetBalance(ctx, pub, rpc.CommitmentConfirmed)
		if err != nil {
			return err
		}
		if result == nil {
			return errors.New("空余额响应")
		}
		balance = result.Value
		return nil
	})
	return balance, err
}
