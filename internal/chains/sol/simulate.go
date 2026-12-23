package sol

import (
	"context"
	"errors"
	"fmt"

	"github.com/gagliardetto/solana-go"
	"github.com/gagliardetto/solana-go/programs/system"
	"github.com/gagliardetto/solana-go/rpc"
)

// MainnetGenesisHash is Solana mainnet-beta genesis (cluster identity).
const MainnetGenesisHash = "5eykt4UsFv8P8NJdTREpY1vzqKqZKvdpKuc147dw2N9d"

type SimulateResult struct {
	UnitsConsumed uint64
	Summary       string
}

func (s *Service) SimulateUnsignedNative(ctx context.Context, fromStr, toStr string, lamports uint64) (*SimulateResult, error) {
	if lamports == 0 {
		return nil, errors.New("SOL 转账数量必须大于 0")
	}
	from, err := solana.PublicKeyFromBase58(fromStr)
	if err != nil || from.IsZero() {
		return nil, errors.New("无效的 Solana 付款地址")
	}
	to, err := solana.PublicKeyFromBase58(toStr)
	if err != nil || to.IsZero() {
		return nil, errors.New("无效的 Solana 收款地址")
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
		bh, err := client.GetLatestBlockhash(ctx, rpc.CommitmentFinalized)
		if err != nil || bh == nil || bh.Value == nil {
			return errors.New("无法读取近期 blockhash")
		}
		ix := system.NewTransferInstruction(lamports, from, to).Build()
		tx, err := solana.NewTransaction([]solana.Instruction{ix}, bh.Value.Blockhash, solana.TransactionPayer(from))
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
