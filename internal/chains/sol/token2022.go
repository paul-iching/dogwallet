package sol

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math/big"

	"github.com/gagliardetto/solana-go"
	associatedtokenaccount "github.com/gagliardetto/solana-go/programs/associated-token-account"
	computebudget "github.com/gagliardetto/solana-go/programs/compute-budget"
	"github.com/gagliardetto/solana-go/programs/system"
	"github.com/gagliardetto/solana-go/programs/token"
	"github.com/gagliardetto/solana-go/rpc"
	"dogwallet/internal/infra"
)

var Token2022ProgramID = solana.MustPublicKeyFromBase58("TokenzQdBNbLqP5VEhdkAS6EPFLC1PHnBqCXEpPxuEb")

type Service struct {
	pool *infra.RPCPool
}

func NewService(pool *infra.RPCPool) *Service {
	return &Service{pool: pool}
}

func parseToken2022Fee(mintData []byte) (bps uint16, maxFee uint64, ok bool) {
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
			newerMax := binary.LittleEndian.Uint64(mintData[offset+98 : offset+106])
			newerBps := binary.LittleEndian.Uint16(mintData[offset+106 : offset+108])
			return newerBps, newerMax, true
		}
		offset += extLen
	}
	return 0, 0, false
}

func (s *Service) TransferNativeSOL(ctx context.Context, privB58, recipientStr string, lamports, priorityMicroLamports uint64) (string, error) {
	if lamports == 0 {
		return "", errors.New("SOL 转账数量必须大于 0")
	}
	senderKey, err := solana.PrivateKeyFromBase58(privB58)
	if err != nil {
		return "", err
	}
	defer clear(senderKey)

	recipient, err := solana.PublicKeyFromBase58(recipientStr)
	if err != nil {
		return "", errors.New("无效的 Solana 收款地址")
	}

	var sigStr string
	err = s.pool.Execute("sol_mainnet", func(rpcURL string) error {
		client := rpc.New(rpcURL)
		var ixs []solana.Instruction
		if priorityMicroLamports > 0 {
			ixs = append(ixs,
				computebudget.NewSetComputeUnitLimitInstruction(200_000).Build(),
				computebudget.NewSetComputeUnitPriceInstruction(priorityMicroLamports).Build(),
			)
		}
		ixs = append(ixs, system.NewTransferInstruction(lamports, senderKey.PublicKey(), recipient).Build())

		bh, err := client.GetLatestBlockhash(ctx, rpc.CommitmentFinalized)
		if err != nil {
			return err
		}
		tx, err := solana.NewTransaction(ixs, bh.Value.Blockhash, solana.TransactionPayer(senderKey.PublicKey()))
		if err != nil {
			return err
		}
		_, _ = tx.Sign(func(k solana.PublicKey) *solana.PrivateKey {
			if k.Equals(senderKey.PublicKey()) {
				return &senderKey
			}
			return nil
		})
		if simRes, simErr := client.SimulateTransaction(ctx, tx); simErr != nil || (simRes != nil && simRes.Value != nil && simRes.Value.Err != nil) {
			return fmt.Errorf("Solana 交易模拟预演未通过")
		}
		sig, err := client.SendTransaction(ctx, tx)
		if err != nil {
			return err
		}
		sigStr = sig.String()
		return nil
	})
	return sigStr, err
}

func (s *Service) TransferSPLOrToken2022(ctx context.Context, privB58, mintStr, recipientStr string, amount uint64, decimals uint8) (string, uint64, error) {
	senderKey, err := solana.PrivateKeyFromBase58(privB58)
	if err != nil {
		return "", 0, err
	}
	defer clear(senderKey)

	mintPub := solana.MustPublicKeyFromBase58(mintStr)
	recipientPub := solana.MustPublicKeyFromBase58(recipientStr)

	var sigStr string
	var feeApplied uint64

	err = s.pool.Execute("sol_mainnet", func(rpcURL string) error {
		client := rpc.New(rpcURL)
		mintAcct, err := client.GetAccountInfo(ctx, mintPub)
		if err != nil || mintAcct.Value == nil {
			return errors.New("无法读取 Mint 账户信息")
		}
		tokenProg := solana.TokenProgramID
		is2022 := mintAcct.Value.Owner.Equals(Token2022ProgramID)
		if is2022 {
			tokenProg = Token2022ProgramID
		}

		srcATA, _, _ := solana.FindAssociatedTokenAddressWithProgram(senderKey.PublicKey(), mintPub, tokenProg)
		dstATA, _, _ := solana.FindAssociatedTokenAddressWithProgram(recipientPub, mintPub, tokenProg)

		var ixs []solana.Instruction
		if _, err := client.GetAccountInfo(ctx, dstATA); err != nil {
			createIx := associatedtokenaccount.NewCreateIdempotentInstruction(senderKey.PublicKey(), recipientPub, mintPub).Build()
			createIx.Accounts()[5].PublicKey = tokenProg
			ixs = append(ixs, createIx)
		}

		if is2022 {
			bps, maxFee, hasFee := parseToken2022Fee(mintAcct.Value.Data.GetBinary())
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
			binary.LittleEndian.PutUint64(data[2:10], amount)
			data[10] = decimals
			binary.LittleEndian.PutUint64(data[11:19], feeApplied)
			ixs = append(ixs, solana.NewInstruction(Token2022ProgramID, solana.AccountMetaSlice{
				solana.Meta(srcATA).WRITE(), solana.Meta(mintPub), solana.Meta(dstATA).WRITE(), solana.Meta(senderKey.PublicKey()).SIGNER(),
			}, data))
		} else {
			ixs = append(ixs, token.NewTransferCheckedInstruction(amount, decimals, srcATA, mintPub, dstATA, senderKey.PublicKey()).Build())
		}

		bh, err := client.GetLatestBlockhash(ctx, rpc.CommitmentFinalized)
		if err != nil {
			return err
		}
		tx, err := solana.NewTransaction(ixs, bh.Value.Blockhash, solana.TransactionPayer(senderKey.PublicKey()))
		if err != nil {
			return err
		}
		_, _ = tx.Sign(func(k solana.PublicKey) *solana.PrivateKey {
			if k.Equals(senderKey.PublicKey()) {
				return &senderKey
			}
			return nil
		})
		sig, err := client.SendTransaction(ctx, tx)
		if err != nil {
			return err
		}
		sigStr = sig.String()
		return nil
	})
	return sigStr, feeApplied, err
}
