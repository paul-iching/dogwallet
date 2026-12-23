package sol

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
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
	pool *infra.RPCPool
}

func NewService(pool *infra.RPCPool) *Service {
	return &Service{pool: pool}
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

func mintDecimalsAndInit(raw []byte, expected uint8) error {
	if len(raw) < 82 || raw[44] != expected || raw[45] != 1 {
		return errors.New("Mint 精度或初始化状态不匹配")
	}
	return nil
}

func findAssociatedTokenAddressWithProgram(wallet, mint, tokenProgram solana.PublicKey) (solana.PublicKey, uint8, error) {
	return solana.FindProgramAddress([][]byte{
		wallet[:],
		tokenProgram[:],
		mint[:],
	}, solana.SPLAssociatedTokenAccountProgramID)
}

func createAssociatedTokenAccountIx(payer, wallet, mint, tokenProgram solana.PublicKey) (solana.Instruction, error) {
	ata, _, err := findAssociatedTokenAddressWithProgram(wallet, mint, tokenProgram)
	if err != nil {
		return nil, err
	}
	return solana.NewInstruction(
		solana.SPLAssociatedTokenAccountProgramID,
		solana.AccountMetaSlice{
			solana.Meta(payer).WRITE().SIGNER(),
			solana.Meta(ata).WRITE(),
			solana.Meta(wallet),
			solana.Meta(mint),
			solana.Meta(solana.SystemProgramID),
			solana.Meta(tokenProgram),
			solana.Meta(solana.SysVarRentPubkey),
		},
		[]byte{},
	), nil
}

type SignedSOLTx struct {
	Tx  *solana.Transaction
	Sig string
}

func (s *Service) SignNativeSOL(ctx context.Context, privB58, recipientStr string, lamports, priorityMicroLamports uint64) (*SignedSOLTx, error) {
	if lamports == 0 {
		return nil, errors.New("SOL 转账数量必须大于 0")
	}
	senderKey, err := solana.PrivateKeyFromBase58(privB58)
	if err != nil {
		return nil, err
	}
	defer clear(senderKey)

	recipient, err := solana.PublicKeyFromBase58(recipientStr)
	if err != nil {
		return nil, errors.New("无效的 Solana 收款地址")
	}

	var signed *SignedSOLTx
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
		if err != nil || bh == nil || bh.Value == nil {
			return errors.New("无法读取近期 blockhash")
		}
		tx, err := solana.NewTransaction(ixs, bh.Value.Blockhash, solana.TransactionPayer(senderKey.PublicKey()))
		if err != nil {
			return err
		}
		simRes, simErr := client.SimulateTransactionWithOpts(ctx, tx, &rpc.SimulateTransactionOpts{
			SigVerify:              false,
			ReplaceRecentBlockhash: true,
			Commitment:             rpc.CommitmentFinalized,
		})
		if simErr != nil || simRes == nil || simRes.Value == nil || simRes.Value.Err != nil {
			return fmt.Errorf("Solana 交易模拟预演未通过")
		}
		sigs, err := tx.Sign(func(k solana.PublicKey) *solana.PrivateKey {
			if k.Equals(senderKey.PublicKey()) {
				return &senderKey
			}
			return nil
		})
		if err != nil {
			return err
		}
		if len(sigs) == 0 {
			return errors.New("缺少 Solana 交易签名")
		}
		signed = &SignedSOLTx{Tx: tx, Sig: sigs[0].String()}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return signed, nil
}

func (s *Service) BroadcastSOL(ctx context.Context, tx *solana.Transaction) (string, error) {
	if tx == nil {
		return "", errors.New("缺少已签名交易")
	}
	var sigStr string
	err := s.pool.Execute("sol_mainnet", func(rpcURL string) error {
		client := rpc.New(rpcURL)
		sig, err := client.SendTransaction(ctx, tx)
		if err != nil {
			return err
		}
		sigStr = sig.String()
		return nil
	})
	return sigStr, err
}

func (s *Service) TransferNativeSOL(ctx context.Context, privB58, recipientStr string, lamports, priorityMicroLamports uint64) (string, error) {
	signed, err := s.SignNativeSOL(ctx, privB58, recipientStr, lamports, priorityMicroLamports)
	if err != nil {
		return "", err
	}
	return s.BroadcastSOL(ctx, signed.Tx)
}

func (s *Service) TransferSPLOrToken2022(ctx context.Context, privB58, mintStr, recipientStr string, amount uint64, decimals uint8) (string, uint64, error) {
	signed, feeApplied, err := s.SignSPLOrToken2022(ctx, privB58, mintStr, recipientStr, amount, decimals)
	if err != nil {
		return "", 0, err
	}
	sig, err := s.BroadcastSOL(ctx, signed.Tx)
	return sig, feeApplied, err
}

func (s *Service) SignSPLOrToken2022(ctx context.Context, privB58, mintStr, recipientStr string, amount uint64, decimals uint8) (*SignedSOLTx, uint64, error) {
	senderKey, err := solana.PrivateKeyFromBase58(privB58)
	if err != nil {
		return nil, 0, err
	}
	defer clear(senderKey)

	mintPub, err := solana.PublicKeyFromBase58(mintStr)
	if err != nil {
		return nil, 0, errors.New("无效的 Mint 地址")
	}
	recipientPub, err := solana.PublicKeyFromBase58(recipientStr)
	if err != nil {
		return nil, 0, errors.New("无效的 Solana 收款地址")
	}
	if mintPub.IsZero() || recipientPub.IsZero() {
		return nil, 0, errors.New("不能使用全零系统地址")
	}

	var (
		out        *SignedSOLTx
		feeApplied uint64
	)

	err = s.pool.Execute("sol_mainnet",
		func(rpcURL string) error {
			client := rpc.New(rpcURL)
			mintAcct, err := client.GetAccountInfo(ctx, mintPub)
			if err != nil || mintAcct == nil || mintAcct.Value == nil {
				return errors.New("无法读取 Mint 账户信息")
			}
			rawMint := mintAcct.Value.Data.GetBinary()
			if err := mintDecimalsAndInit(rawMint, decimals); err != nil {
				return err
			}
			tokenProg := solana.TokenProgramID
			is2022 := mintAcct.Value.Owner.Equals(Token2022ProgramID)
			if is2022 {
				tokenProg = Token2022ProgramID
			} else if !mintAcct.Value.Owner.Equals(solana.TokenProgramID) {
				return errors.New("Mint owner 无效")
			}

			srcATA, _, err := findAssociatedTokenAddressWithProgram(senderKey.PublicKey(), mintPub, tokenProg)
			if err != nil {
				return err
			}
			dstATA, _, err := findAssociatedTokenAddressWithProgram(recipientPub, mintPub, tokenProg)
			if err != nil {
				return err
			}

			var ixs []solana.Instruction
			if dstInfo, dstErr := client.GetAccountInfo(ctx, dstATA); dstErr != nil || dstInfo == nil || dstInfo.Value == nil {
				createIx, createErr := createAssociatedTokenAccountIx(senderKey.PublicKey(), recipientPub, mintPub, tokenProg)
				if createErr != nil {
					return createErr
				}
				ixs = append(ixs, createIx)
			}

			if is2022 {
				bps, maxFee, hasFee := parseToken2022Fee(rawMint)
				if hasFee {
					if epochInfo, epochErr := client.GetEpochInfo(ctx, rpc.CommitmentFinalized); epochErr == nil && epochInfo != nil {
						bps, maxFee, hasFee = parseToken2022FeeAtEpoch(rawMint, epochInfo.Epoch)
					}
					if bps > 10000 {
						return errors.New("无效 Token-2022 费率")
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
				var data []byte
				if hasFee {
					data = make([]byte, 19)
					data[0] = 26
					data[1] = 1
					binary.LittleEndian.PutUint64(data[2:10], amount)
					data[10] = decimals
					binary.LittleEndian.PutUint64(data[11:19], feeApplied)
				} else {
					data = make([]byte, 10)
					data[0] = 12
					binary.LittleEndian.PutUint64(data[1:9], amount)
					data[9] = decimals
				}
				ixs = append(ixs, solana.NewInstruction(Token2022ProgramID, solana.AccountMetaSlice{
					solana.Meta(srcATA).WRITE(), solana.Meta(mintPub), solana.Meta(dstATA).WRITE(), solana.Meta(senderKey.PublicKey()).SIGNER(),
				}, data))
			} else {
				ixs = append(ixs, token.NewTransferCheckedInstruction(amount, decimals, srcATA, mintPub, dstATA, senderKey.PublicKey(), nil).Build())
			}

			bh, err := client.GetLatestBlockhash(ctx, rpc.CommitmentFinalized)
			if err != nil {
				return err
			}
			tx, err := solana.NewTransaction(ixs, bh.Value.Blockhash, solana.TransactionPayer(senderKey.PublicKey()))
			if err != nil {
				return err
			}
			simRes, simErr := client.SimulateTransactionWithOpts(ctx, tx, &rpc.SimulateTransactionOpts{
				SigVerify:              false,
				ReplaceRecentBlockhash: true,
				Commitment:             rpc.CommitmentFinalized,
			})
			if simErr != nil || simRes == nil || simRes.Value == nil || simRes.Value.Err != nil {
				return fmt.Errorf("Solana 交易模拟预演未通过")
			}
			sigs, err := tx.Sign(func(k solana.PublicKey) *solana.PrivateKey {
				if k.Equals(senderKey.PublicKey()) {
					return &senderKey
				}
				return nil
			})
			if err != nil {
				return err
			}
			if len(sigs) == 0 {
				return errors.New("缺少 Solana 交易签名")
			}
			out = &SignedSOLTx{Tx: tx, Sig: sigs[0].String()}
			return nil
		},
	)
	if err != nil {
		return nil, 0, err
	}
	return out, feeApplied, nil
}

func (s *Service) SimulateUnsignedToken(ctx context.Context, fromStr, mintStr, recipientStr string, amount uint64, decimals uint8) (*SimulateResult, error) {
	from, err := solana.PublicKeyFromBase58(fromStr)
	if err != nil || from.IsZero() {
		return nil, errors.New("无效的 Solana 付款地址")
	}
	mintPub, err := solana.PublicKeyFromBase58(mintStr)
	if err != nil {
		return nil, errors.New("无效的 Mint 地址")
	}
	recipientPub, err := solana.PublicKeyFromBase58(recipientStr)
	if err != nil {
		return nil, errors.New("无效的 Solana 收款地址")
	}
	if mintPub.IsZero() || recipientPub.IsZero() {
		return nil, errors.New("不能使用全零系统地址")
	}
	var out *SimulateResult
	err = s.pool.Execute("sol_mainnet", func(rpcURL string) error {
		client := rpc.New(rpcURL)
		genesis, err := client.GetGenesisHash(ctx)
		if err != nil {
			return err
		}
		if genesis.String() != MainnetGenesisHash {
			return errors.New("Solana 创世哈希不是主网")
		}
		mintAcct, err := client.GetAccountInfo(ctx, mintPub)
		if err != nil || mintAcct == nil || mintAcct.Value == nil {
			return errors.New("无法读取 Mint 账户信息")
		}
		rawMint := mintAcct.Value.Data.GetBinary()
		if err := mintDecimalsAndInit(rawMint, decimals); err != nil {
			return err
		}
		tokenProg := solana.TokenProgramID
		is2022 := mintAcct.Value.Owner.Equals(Token2022ProgramID)
		if is2022 {
			tokenProg = Token2022ProgramID
		} else if !mintAcct.Value.Owner.Equals(solana.TokenProgramID) {
			return errors.New("Mint owner 无效")
		}
		srcATA, _, err := findAssociatedTokenAddressWithProgram(from, mintPub, tokenProg)
		if err != nil {
			return err
		}
		dstATA, _, err := findAssociatedTokenAddressWithProgram(recipientPub, mintPub, tokenProg)
		if err != nil {
			return err
		}
		var ixs []solana.Instruction
		if dstInfo, dstErr := client.GetAccountInfo(ctx, dstATA); dstErr != nil || dstInfo == nil || dstInfo.Value == nil {
			createIx, createErr := createAssociatedTokenAccountIx(from, recipientPub, mintPub, tokenProg)
			if createErr != nil {
				return createErr
			}
			ixs = append(ixs, createIx)
		}
		if is2022 {
			var data []byte
			bps, maxFee, hasFee := parseToken2022Fee(rawMint)
			var feeApplied uint64
			if hasFee && bps > 0 {
				num := new(big.Int).Mul(new(big.Int).SetUint64(amount), big.NewInt(int64(bps)))
				num.Add(num, big.NewInt(9999))
				feeApplied = new(big.Int).Div(num, big.NewInt(10000)).Uint64()
				if feeApplied > maxFee {
					feeApplied = maxFee
				}
				data = make([]byte, 19)
				data[0] = 26
				data[1] = 1
				binary.LittleEndian.PutUint64(data[2:10], amount)
				data[10] = decimals
				binary.LittleEndian.PutUint64(data[11:19], feeApplied)
			} else {
				data = make([]byte, 10)
				data[0] = 12
				binary.LittleEndian.PutUint64(data[1:9], amount)
				data[9] = decimals
			}
			ixs = append(ixs, solana.NewInstruction(Token2022ProgramID, solana.AccountMetaSlice{
				solana.Meta(srcATA).WRITE(), solana.Meta(mintPub), solana.Meta(dstATA).WRITE(), solana.Meta(from).SIGNER(),
			}, data))
		} else {
			ixs = append(ixs, token.NewTransferCheckedInstruction(amount, decimals, srcATA, mintPub, dstATA, from, nil).Build())
		}
		bh, err := client.GetLatestBlockhash(ctx, rpc.CommitmentFinalized)
		if err != nil || bh == nil || bh.Value == nil {
			return errors.New("无法读取近期 blockhash")
		}
		tx, err := solana.NewTransaction(ixs, bh.Value.Blockhash, solana.TransactionPayer(from))
		if err != nil {
			return err
		}
		sim, err := client.SimulateTransactionWithOpts(ctx, tx, &rpc.SimulateTransactionOpts{
			SigVerify:              false,
			ReplaceRecentBlockhash: true,
			Commitment:             rpc.CommitmentFinalized,
		})
		if err != nil {
			return err
		}
		if sim == nil || sim.Value == nil || sim.Value.Err != nil {
			return fmt.Errorf("Solana 无签名模拟未通过")
		}
		var units uint64
		if sim.Value.UnitsConsumed != nil {
			units = *sim.Value.UnitsConsumed
		}
		out = &SimulateResult{UnitsConsumed: units, Summary: fmt.Sprintf("无签名模拟通过 · compute units %d", units)}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
