package ui

import (
	"errors"

	"dogwallet/internal/chains/btc"
	"dogwallet/internal/model"
)

var errBTCSendFrozenToNative = errors.New("当前仅支持 Native SegWit 发送与签名，暂不可使用 Taproot / Legacy / Nested")

func NativeSegWitAddress(acc model.AccountMeta) (string, error) {
	addr := acc.Addresses.BTCNative
	if addr == "" {
		addr = acc.Addresses.BTC
	}
	if !btc.IsNativeSegWit(addr) {
		return "", errors.New("缺少 Native SegWit 地址")
	}
	return addr, nil
}

func NativeSegWitSendAddress(acc model.AccountMeta) (string, error) {
	t := acc.DefaultBTCAddressType
	if t != "" && t != model.BTCNative {
		return "", errBTCSendFrozenToNative
	}
	return NativeSegWitAddress(acc)
}
