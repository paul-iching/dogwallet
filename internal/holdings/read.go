// Package holdings reads public balances only. Symbols are untrusted display labels.
package holdings

import (
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"regexp"
	"sort"
	"strings"

	"dogwallet/internal/chains/sol"
	"dogwallet/internal/infra"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/gagliardetto/solana-go"
	"github.com/gagliardetto/solana-go/rpc"
)

type Token struct {
	Network, Contract, Symbol, Amount string
	Decimals                          uint8
}

func (t Token) Key() string { return t.Network + ":" + t.Contract }

// FormatUnits converts a nonnegative atomic amount without rounding.
func FormatUnits(n *big.Int, decimals uint8) string {
	if n == nil {
		return "0"
	}
	s := n.String()
	if decimals == 0 {
		return s
	}
	d := int(decimals)
	if len(s) <= d {
		s = strings.Repeat("0", d+1-len(s)) + s
	}
	i := len(s) - d
	return strings.TrimRight(strings.TrimRight(s[:i]+"."+s[i:], "0"), ".")
}

var invalid = errors.New("invalid token response")
var label = regexp.MustCompile("^[a-zA-Z0-9._-]{1,16}$")

type caller interface {
	ChainID(context.Context) (*big.Int, error)
	CallContract(context.Context, ethereum.CallMsg, *big.Int) ([]byte, error)
}

func ReadERC(ctx context.Context, c caller, id uint64, owner, contract common.Address) (string, string, uint8, error) {
	chain, err := c.ChainID(ctx)
	if err != nil {
		return "", "", 0, err
	}
	if chain == nil || !chain.IsUint64() || chain.Uint64() != id {
		return "", "", 0, errors.New("unexpected RPC chain ID")
	}
	call := func(data []byte) ([]byte, error) {
		return c.CallContract(ctx, ethereum.CallMsg{To: &contract, Data: data}, nil)
	}
	d, err := call(common.FromHex("0x313ce567")) // decimals()
	if err != nil {
		return "", "", 0, err
	}
	if len(d) != 32 || new(big.Int).SetBytes(d).BitLen() > 8 {
		return "", "", 0, invalid
	}
	b, err := call(append(common.FromHex("0x70a08231"), common.LeftPadBytes(owner.Bytes(), 32)...)) // balanceOf(address)
	if err != nil {
		return "", "", 0, err
	}
	if len(b) != 32 {
		return "", "", 0, invalid
	}
	symbol := "ERC-20"
	if data, e := call(common.FromHex("0x95d89b41")); e == nil && len(data) == 96 {
		typ, _ := abi.NewType("string", "", nil)
		if fields, e := (abi.Arguments{{Type: typ}}).Unpack(data); e == nil && len(fields) == 1 {
			if s, ok := fields[0].(string); ok && label.MatchString(s) {
				symbol = s
			}
		}
	}
	return symbol, FormatUnits(new(big.Int).SetBytes(b), d[31]), d[31], nil
}

func ERC20(ctx context.Context, pool *infra.RPCPool, key string, id uint64, owner, contract string) (Token, error) {
	if !common.IsHexAddress(owner) || !common.IsHexAddress(contract) || common.HexToAddress(contract) == (common.Address{}) {
		return Token{}, invalid
	}
	t := Token{Network: key, Contract: common.HexToAddress(contract).Hex()}
	var badContract bool
	err := pool.Execute(key, func(url string) error {
		c, err := ethclient.DialContext(ctx, url)
		if err != nil {
			return err
		}
		defer c.Close()
		t.Symbol, t.Amount, t.Decimals, err = ReadERC(ctx, c, id, common.HexToAddress(owner), common.HexToAddress(contract))
		// Malformed contract data is not a failure of the shared RPC endpoint.
		if errors.Is(err, invalid) || (err != nil && strings.Contains(err.Error(), "execution reverted")) {
			badContract = true
			return nil
		}
		return err
	})
	if badContract {
		return Token{}, invalid
	}
	return t, err
}

func Solana(ctx context.Context, pool *infra.RPCPool, address string, extended bool) ([]Token, error) {
	owner, err := solana.PublicKeyFromBase58(address)
	if err != nil {
		return nil, err
	}
	program, name := solana.TokenProgramID, "SPL"
	if extended {
		program, name = sol.Token2022ProgramID, "Token-2022"
	}
	var tokens []Token
	err = pool.Execute("sol_mainnet", func(url string) error {
		r, e := rpc.New(url).GetTokenAccountsByOwner(ctx, owner, &rpc.GetTokenAccountsConfig{ProgramId: &program}, &rpc.GetTokenAccountsOpts{Encoding: solana.EncodingJSONParsed, Commitment: rpc.CommitmentConfirmed})
		if e != nil {
			return e
		}
		if r == nil {
			return invalid
		}
		var rows []json.RawMessage
		seen := map[solana.PublicKey]bool{}
		for _, v := range r.Value {
			if v == nil || v.Account.Data == nil || v.Account.Owner != program || seen[v.Pubkey] {
				return invalid
			}
			seen[v.Pubkey] = true
			rows = append(rows, v.Account.Data.GetRawJSON())
		}
		tokens, e = aggregate(rows, address, name)
		return e
	})
	return tokens, err
}

func aggregate(rows []json.RawMessage, owner, name string) ([]Token, error) {
	sums := map[string]*big.Int{}
	precision := map[string]uint8{}
	for _, row := range rows {
		var v struct {
			Parsed struct {
				Info struct {
					Mint, Owner string
					TokenAmount struct {
						Amount   string
						Decimals *uint8
					}
				}
			}
		}
		if json.Unmarshal(row, &v) != nil {
			return nil, invalid
		}
		x := v.Parsed.Info
		if _, e := solana.PublicKeyFromBase58(x.Mint); e != nil || x.Owner != owner || x.TokenAmount.Decimals == nil {
			return nil, invalid
		}
		n, ok := new(big.Int).SetString(x.TokenAmount.Amount, 10)
		if !ok || !n.IsUint64() {
			return nil, invalid
		}
		if sums[x.Mint] == nil {
			sums[x.Mint] = new(big.Int)
			precision[x.Mint] = *x.TokenAmount.Decimals
		}
		if precision[x.Mint] != *x.TokenAmount.Decimals {
			return nil, invalid
		}
		sums[x.Mint].Add(sums[x.Mint], n)
	}
	var out []Token
	for mint, n := range sums {
		if n.Sign() > 0 {
			out = append(out, Token{"SOL", mint, name, FormatUnits(n, precision[mint]), precision[mint]})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Contract < out[j].Contract })
	return out, nil
}
