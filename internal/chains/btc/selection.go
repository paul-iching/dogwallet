package btc

import (
	"encoding/hex"
	"errors"
	"sort"
	"strings"
)

const (
	minOutputSats     int64 = 546 // DogWallet's conservative minimum for all supported scripts.
	maxStandardVBytes int64 = 100_000
	maxSearchNodes          = 100_000
	maxSearchInputs         = 64
)

// validatedInputs normalizes outpoints and checks the entire snapshot, even
// inputs which will not be selected. Callers must still check ownership.
func validatedInputs(utxos []UTXO) ([]UTXO, error)        { return normalizeInputs(utxos, false) }
func validateSnapshotInputs(utxos []UTXO) ([]UTXO, error) { return normalizeInputs(utxos, true) }

func normalizeInputs(utxos []UTXO, allowZero bool) ([]UTXO, error) {
	result := make([]UTXO, 0, len(utxos))
	type outpoint struct {
		hash  [32]byte
		index uint32
	}
	seen := make(map[outpoint]struct{}, len(utxos))
	var total int64
	for _, u := range utxos {
		if len(u.TxID) != 64 {
			return nil, errors.New("无效的 BTC 交易 ID")
		}
		var h [32]byte
		_, err := hex.Decode(h[:], []byte(u.TxID))
		if err != nil || u.ValueSats < 0 || !allowZero && u.ValueSats == 0 || u.ValueSats > maxSats-total {
			return nil, errors.New("无效的 BTC 输入")
		}
		op := outpoint{hash: h, index: u.Vout}
		if _, ok := seen[op]; ok {
			return nil, errors.New("重复的 BTC 输入")
		}
		seen[op] = struct{}{}
		u.TxID = strings.ToLower(u.TxID)
		result = append(result, u)
		total += u.ValueSats
	}
	return result, nil
}

func selectCoins(utxos []UTXO, target, rate int64, estimate func(int, int) int64) (*CoinSelectionResult, error) {
	if target < minOutputSats || target > maxSats {
		return nil, errors.New("转账金额超出钱包允许范围")
	}
	if rate < 1 {
		rate = 1
	}
	if rate > maxSats/maxStandardVBytes {
		return nil, errors.New("费率过大")
	}
	sorted, err := validatedInputs(utxos)
	if err != nil {
		return nil, err
	}
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].ValueSats != sorted[j].ValueSats {
			return sorted[i].ValueSats > sorted[j].ValueSats
		}
		if sorted[i].TxID != sorted[j].TxID {
			return sorted[i].TxID < sorted[j].TxID
		}
		return sorted[i].Vout < sorted[j].Vout
	})

	// Rounded weight can change the marginal cost by one vbyte. Only
	// remove coins that cannot increase spendable value even at the lower bound.
	marginal := max(int64(0), estimate(1, 1)-estimate(0, 1)-1) * rate
	end := len(sorted)
	for end > 0 && sorted[end-1].ValueSats <= marginal {
		end--
	}
	sorted = sorted[:end]

	var best *CoinSelectionResult
	consider := func(inputs []UTXO, total int64) bool {
		n := len(inputs)
		v1 := estimate(n, 1)
		if n == 0 || v1 > maxStandardVBytes || total < target+v1*rate {
			return false
		}
		fee, change := total-target, int64(0)
		v2 := estimate(n, 2)
		if v2 <= maxStandardVBytes && total-target-v2*rate >= minOutputSats {
			fee = v2 * rate
			change = total - target - fee
		} else if fee-v1*rate >= minOutputSats+(v2-v1)*rate {
			// Too large for a change output because of the size limit; never
			// burn otherwise spendable change as an unexpected fee.
			return false
		}
		if best == nil || fee < best.FeeSats || fee == best.FeeSats && n < len(best.Selected) {
			best = &CoinSelectionResult{Selected: append([]UTXO(nil), inputs...), TotalInput: total, FeeSats: fee, ChangeSats: change}
		}
		return true
	}

	// Always find a feasible largest-first candidate before the optional
	// search. Also examine every single coin, including ones beyond the DFS cap.
	var sum int64
	for i, u := range sorted {
		if estimate(i+1, 1) > maxStandardVBytes {
			break
		}
		sum += u.ValueSats
		if consider(sorted[:i+1], sum) {
			break
		}
	}
	for i, u := range sorted {
		consider(sorted[i:i+1], u.ValueSats)
	}
	if best != nil && len(best.Selected) == 1 && best.FeeSats == estimate(1, 1)*rate {
		return best, nil
	}

	// Bounded branch-and-bound. Search only a bounded subset and reuse a
	// preallocated path. Suffix sums prune branches that cannot fund the payment.
	search := sorted[:min(len(sorted), maxSearchInputs)]
	suffix := make([]int64, len(search)+1)
	for i := len(search) - 1; i >= 0; i-- {
		suffix[i] = suffix[i+1] + search[i].ValueSats
	}
	path := make([]UTXO, 0, len(search))
	nodes := 0
	var dfs func(int, int64)
	dfs = func(i int, total int64) {
		if nodes >= maxSearchNodes {
			return
		}
		nodes++
		if len(path) > 0 {
			fee := estimate(len(path), 1) * rate
			if best != nil && (fee > best.FeeSats || fee == best.FeeSats && len(path) >= len(best.Selected)) {
				return
			}
			if consider(path, total) {
				return
			}
		}
		if i == len(search) || total+suffix[i] < target+estimate(max(1, len(path)), 1)*rate {
			return
		}
		path = append(path, search[i])
		dfs(i+1, total+search[i].ValueSats)
		path = path[:len(path)-1]
		dfs(i+1, total)
	}
	dfs(0, 0)
	if best != nil {
		return best, nil
	}
	return nil, errors.New("可用 UTXO 余额不足以支付转账及矿工费，或超过单笔交易大小限制")
}
