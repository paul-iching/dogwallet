package sol

import (
	"context"
	"errors"

	"github.com/gagliardetto/solana-go"
	"github.com/gagliardetto/solana-go/rpc"
)

func LamportsToSOL(lamports uint64) float64 {
	return float64(lamports) / 1e9
}

func (s *Service) GetNativeBalance(ctx context.Context, addr string) (uint64, error) {
	pub, err := solana.PublicKeyFromBase58(addr)
	if err != nil || pub.IsZero() {
		return 0, errors.New("无效的 Solana 地址")
	}
	var lamports uint64
	err = s.pool.Execute("sol_mainnet", func(rpcURL string) error {
		client := rpc.New(rpcURL)
		out, err := client.GetBalance(ctx, pub, rpc.CommitmentFinalized)
		if err != nil {
			return err
		}
		if out == nil {
			return errors.New("无法读取 SOL 余额")
		}
		lamports = out.Value
		return nil
	})
	return lamports, err
}
