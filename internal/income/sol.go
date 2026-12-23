package income

import (
	"context"
	"math/big"
	"sort"
	"time"

	"dogwallet/internal/chains/sol"

	"github.com/gagliardetto/solana-go"
)

type tokenBalance struct {
	Owner, Mint   string
	UiTokenAmount struct {
		Amount   string
		Decimals uint8
	}
}
type solTx struct {
	BlockTime   int64
	Transaction struct {
		Signatures []string
		Message    struct{ AccountKeys []struct{ Pubkey string } }
	}
	Meta *struct {
		Err                                 any
		PreBalances, PostBalances           []uint64
		PreTokenBalances, PostTokenBalances []tokenBalance
	}
}

func solDelta(tx solTx, owner, sig string) ([]Receipt, error) {
	m := tx.Meta
	if m == nil || len(tx.Transaction.Signatures) == 0 || tx.Transaction.Signatures[0] != sig || tx.BlockTime <= 0 {
		return nil, bad
	}
	if m.Err != nil {
		return nil, nil
	}
	var rows []Receipt
	for i, k := range tx.Transaction.Message.AccountKeys {
		if k.Pubkey != owner {
			continue
		}
		if i >= len(m.PreBalances) || i >= len(m.PostBalances) {
			return nil, bad
		}
		if m.PostBalances[i] > m.PreBalances[i] {
			amount := new(big.Int).SetUint64(m.PostBalances[i] - m.PreBalances[i])
			rows = append(rows, Receipt{sig, "SOL", "", decimal(amount, 9) + " SOL", tx.BlockTime})
		}
	}
	sums := map[string]*big.Int{}
	precision := map[string]uint8{}
	for i, list := range [][]tokenBalance{m.PreTokenBalances, m.PostTokenBalances} {
		for _, t := range list {
			if t.Owner != owner {
				continue
			}
			if _, e := solana.PublicKeyFromBase58(t.Mint); e != nil {
				return nil, bad
			}
			value, ok := new(big.Int).SetString(t.UiTokenAmount.Amount, 10)
			if !ok || !value.IsUint64() {
				return nil, bad
			}
			if sums[t.Mint] == nil {
				sums[t.Mint] = new(big.Int)
				precision[t.Mint] = t.UiTokenAmount.Decimals
			}
			if precision[t.Mint] != t.UiTokenAmount.Decimals {
				return nil, bad
			}
			if i == 0 {
				value.Neg(value)
			}
			sums[t.Mint].Add(sums[t.Mint], value)
		}
	}
	for mint, n := range sums {
		if n.Sign() > 0 {
			rows = append(rows, Receipt{sig, mint, "", decimal(n, precision[mint]) + " SPL · " + mint, tx.BlockTime})
		}
	}
	return rows, nil
}

func solanaReceipts(ctx context.Context, c Caller, owner string) ([]Receipt, error) {
	accounts := []string{owner}
	var partial error
	for _, p := range []solana.PublicKey{solana.TokenProgramID, sol.Token2022ProgramID} {
		var res struct{ Value []struct{ Pubkey string } }
		if e := c.CallContext(ctx, &res, "getTokenAccountsByOwner", owner, map[string]string{"programId": p.String()}, map[string]any{"commitment": "finalized", "encoding": "base64", "dataSlice": map[string]int{"offset": 0, "length": 0}}); e != nil {
			partial = e
			continue
		}
		for _, item := range res.Value {
			accounts = append(accounts, item.Pubkey)
		}
	}
	sort.Strings(accounts[1:])
	// Rotate the bounded token account window instead of starving later accounts.
	if len(accounts) > 9 {
		tokens := accounts[1:]
		start := int((time.Now().Unix() / 60) * 8 % int64(len(tokens)))
		accounts = []string{owner}
		for i := 0; i < 8; i++ {
			accounts = append(accounts, tokens[(start+i)%len(tokens)])
		}
	}
	type signature struct {
		Signature string
		Slot      uint64
		Err       any
	}
	var signatures []signature
	seen := map[string]bool{}
	for _, addr := range accounts[:min(9, len(accounts))] {
		var list []signature
		if e := c.CallContext(ctx, &list, "getSignaturesForAddress", addr, map[string]any{"commitment": "finalized", "limit": 10}); e != nil {
			partial = e
			continue
		}
		for _, s := range list {
			if s.Err == nil && !seen[s.Signature] {
				seen[s.Signature] = true
				signatures = append(signatures, s)
			}
		}
	}
	sort.Slice(signatures, func(i, j int) bool { return signatures[i].Slot > signatures[j].Slot })
	var rows []Receipt
	for _, s := range signatures[:min(10, len(signatures))] {
		if _, e := solana.SignatureFromBase58(s.Signature); e != nil {
			return rows, bad
		}
		var tx solTx
		if e := c.CallContext(ctx, &tx, "getTransaction", s.Signature, map[string]any{"encoding": "jsonParsed", "commitment": "finalized", "maxSupportedTransactionVersion": 0}); e != nil {
			partial = e
			continue
		}
		added, e := solDelta(tx, owner, s.Signature)
		if e != nil {
			partial = e
			continue
		}
		rows = append(rows, added...)
	}
	return rows, partial
}
