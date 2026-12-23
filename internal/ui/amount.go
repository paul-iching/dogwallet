package ui

import (
	"errors"
	"math/big"
	"strings"
)

func DecimalToBaseUnits(amount string, decimals uint8) (*big.Int, error) {
	s := strings.TrimSpace(amount)
	if s == "" || strings.HasPrefix(s, "-") {
		return nil, errors.New("数量必须为正数")
	}
	parts := strings.SplitN(s, ".", 2)
	whole := parts[0]
	if whole == "" {
		whole = "0"
	}
	frac := ""
	if len(parts) == 2 {
		frac = parts[1]
	}
	if strings.ContainsAny(whole+frac, "eE+") {
		return nil, errors.New("不支持科学计数法")
	}
	for _, r := range whole + frac {
		if r < '0' || r > '9' {
			return nil, errors.New("数量包含非法字符")
		}
	}
	if uint8(len(frac)) > decimals {
		return nil, errors.New("超过代币精度")
	}
	frac = frac + strings.Repeat("0", int(decimals)-len(frac))
	combined := whole + frac
	combined = strings.TrimLeft(combined, "0")
	if combined == "" {
		return nil, errors.New("数量必须大于 0")
	}
	n := new(big.Int)
	if _, ok := n.SetString(combined, 10); !ok {
		return nil, errors.New("数量溢出")
	}
	if n.Sign() <= 0 {
		return nil, errors.New("数量必须大于 0")
	}
	if n.BitLen() > 256 {
		return nil, errors.New("数量溢出")
	}
	return n, nil
}

func FormatUnits(n *big.Int, decimals uint8) string {
	if n == nil || n.Sign() < 0 {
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
