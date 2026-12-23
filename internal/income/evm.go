package income

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"strings"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
)

type block struct {
	Number, Timestamp hexutil.Uint64
	Transactions      []struct {
		From  common.Address
		To    *common.Address
		Hash  common.Hash
		Value hexutil.Big
	}
}

func evmReceipts(ctx context.Context, c Caller, n Network, last uint64) ([]Receipt, uint64, error) {
	var id hexutil.Uint64
	if e := c.CallContext(ctx, &id, "eth_chainId"); e != nil || uint64(id) != n.ID {
		return nil, last, errors.New("链 ID 不匹配")
	}
	var head struct{ Number hexutil.Uint64 }
	if e := c.CallContext(ctx, &head, "eth_getBlockByNumber", "finalized", false); e != nil || head.Number == 0 {
		return nil, last, errors.New("无法读取 finalized 区块")
	}
	end := uint64(head.Number)
	if last == 0 && end > 256 {
		last = end - 256
	}
	if end <= last {
		return nil, last, nil
	}
	end = min(end, last+1000)
	owner := common.HexToAddress(n.Address)
	var rows []Receipt
	balance := func(height uint64) (*big.Int, error) {
		var b hexutil.Big
		err := c.CallContext(ctx, &b, "eth_getBalance", owner, hexutil.EncodeUint64(height))
		return (*big.Int)(&b), err
	}
	startBal, e := balance(last)
	if e != nil {
		return nil, last, e
	}
	endBal, e := balance(end)
	if e != nil {
		return nil, last, e
	}
	// Narrow changed intervals without downloading every full block on busy L2s.
	var walk func(uint64, uint64, *big.Int, *big.Int) error
	walk = func(lo, hi uint64, before, after *big.Int) error {
		if after.Cmp(before) == 0 {
			return nil
		}
		if hi-lo > 1 {
			mid := lo + (hi-lo)/2
			b, e := balance(mid)
			if e != nil {
				return e
			}
			if e = walk(lo, mid, before, b); e != nil {
				return e
			}
			return walk(mid, hi, b, after)
		}
		var b block
		if e := c.CallContext(ctx, &b, "eth_getBlockByNumber", hexutil.EncodeUint64(hi), true); e != nil {
			return e
		}
		if uint64(b.Number) != hi || b.Timestamp == 0 {
			return bad
		}
		for _, tx := range b.Transactions {
			if tx.To == nil || *tx.To != owner || tx.From == owner || tx.Value.ToInt().Sign() <= 0 {
				continue
			}
			var receipt struct {
				Status          hexutil.Uint64
				TransactionHash common.Hash
			}
			if e := c.CallContext(ctx, &receipt, "eth_getTransactionReceipt", tx.Hash); e != nil {
				return e
			}
			if receipt.TransactionHash != tx.Hash {
				return bad
			}
			if receipt.Status == 1 {
				rows = append(rows, Receipt{tx.Hash.Hex(), "native", tx.From.Hex(), decimal(tx.Value.ToInt(), n.Decimals) + " " + n.Symbol, int64(b.Timestamp)})
			}
		}
		return nil
	}
	if e = walk(last, end, startBal, endBal); e != nil {
		return nil, last, e
	}
	if len(n.Contracts) == 0 {
		return rows, end, nil
	}
	topic := crypto.Keccak256Hash([]byte("Transfer(address,address,uint256)"))
	target := common.BytesToHash(owner.Bytes())
	query := map[string]any{"fromBlock": hexutil.EncodeUint64(last + 1), "toBlock": hexutil.EncodeUint64(end), "address": n.Contracts, "topics": []any{topic, nil, target}}
	var logs []types.Log
	if e = c.CallContext(ctx, &logs, "eth_getLogs", query); e != nil {
		return rows, last, e
	}
	allowed := map[common.Address]bool{}
	for _, s := range n.Contracts {
		allowed[common.HexToAddress(s)] = true
	}
	for _, l := range logs {
		if l.Removed || len(l.Topics) != 3 || l.Topics[0] != topic || l.Topics[2] != target || l.Topics[1] == target || len(l.Data) != 32 || !allowed[l.Address] {
			continue
		}
		amount := new(big.Int).SetBytes(l.Data)
		if amount.Sign() == 0 {
			continue
		}
		var raw hexutil.Bytes
		if e = c.CallContext(ctx, &raw, "eth_call", map[string]string{"to": l.Address.Hex(), "data": "0x313ce567"}, hexutil.EncodeUint64(l.BlockNumber)); e != nil {
			return rows, last, e
		}
		if len(raw) != 32 || new(big.Int).SetBytes(raw).BitLen() > 8 {
			return rows, last, bad
		}
		var stamp struct{ Timestamp hexutil.Uint64 }
		if e = c.CallContext(ctx, &stamp, "eth_getBlockByNumber", hexutil.EncodeUint64(l.BlockNumber), false); e != nil || stamp.Timestamp == 0 {
			return rows, last, bad
		}
		rows = append(rows, Receipt{l.TxHash.Hex(), fmt.Sprintf("%s:%d", strings.ToLower(l.Address.Hex()), l.Index), common.BytesToAddress(l.Topics[1].Bytes()).Hex(), decimal(amount, raw[31]) + " ERC-20 · " + l.Address.Hex(), int64(stamp.Timestamp)})
	}
	return rows, end, nil
}
