package chains

import (
	"errors"
	"fmt"
	"strings"

	"github.com/btcsuite/btcd/btcutil"
	"github.com/btcsuite/btcd/chaincfg"
	"github.com/ethereum/go-ethereum/common"
	"github.com/gagliardetto/solana-go"
)

type AddressValidationResult struct {
	Valid         bool
	DetectedChain string
	Normalized    string
	IsPDA         bool
	Warning       string
}

func ValidateAndNormalizeAddress(expectedChain string, rawAddr string, btcParams *chaincfg.Params) (*AddressValidationResult, error) {
	addr := strings.TrimSpace(rawAddr)
	if addr == "" {
		return nil, errors.New("收款地址不能为空")
	}
	chain := strings.ToUpper(strings.TrimSpace(expectedChain))
	switch chain {
	case "ETH":
		return validateETHAddress(addr)
	case "BTC":
		if btcParams == nil {
			btcParams = &chaincfg.MainNetParams
		}
		return validateBTCAddress(addr, btcParams)
	case "SOL":
		return validateSOLAddress(addr)
	default:
		return nil, fmt.Errorf("不支持的链类型: %s", expectedChain)
	}
}

func DetectAddressChain(rawAddr string, btcParams *chaincfg.Params) (string, error) {
	addr := strings.TrimSpace(rawAddr)
	if addr == "" {
		return "", errors.New("地址为空")
	}
	if btcParams == nil {
		btcParams = &chaincfg.MainNetParams
	}
	if _, err := validateETHAddress(addr); err == nil {
		return "ETH", nil
	}
	if _, err := validateBTCAddress(addr, btcParams); err == nil {
		return "BTC", nil
	}
	if _, err := validateSOLAddress(addr); err == nil {
		return "SOL", nil
	}
	return "", errors.New("无法识别的地址格式，请检查是否抄写有误")
}

func validateETHAddress(addr string) (*AddressValidationResult, error) {
	if !strings.HasPrefix(addr, "0x") && !strings.HasPrefix(addr, "0X") {
		return nil, errors.New("ETH 地址必须以 0x 开头")
	}
	if len(addr) != 42 || !common.IsHexAddress(addr) {
		return nil, errors.New("ETH 地址长度或十六进制字符无效")
	}
	if common.HexToAddress(addr) == (common.Address{}) {
		return nil, errors.New("禁止向零地址转账")
	}
	hexPart := addr[2:]
	isAllLower := hexPart == strings.ToLower(hexPart)
	isAllUpper := hexPart == strings.ToUpper(hexPart)
	checksummed := common.HexToAddress(addr).Hex()

	if !isAllLower && !isAllUpper && addr != checksummed {
		return nil, errors.New("ETH 地址 EIP-55 校验和验证失败，地址可能被篡改或存在字符错误")
	}
	var warn string
	if isAllLower || isAllUpper {
		warn = "输入地址不含 EIP-55 大小写校验，已自动转换为标准校验和格式"
	}
	return &AddressValidationResult{Valid: true, DetectedChain: "ETH", Normalized: checksummed, Warning: warn}, nil
}

func validateBTCAddress(addr string, params *chaincfg.Params) (*AddressValidationResult, error) {
	decoded, err := btcutil.DecodeAddress(addr, params)
	if err != nil {
		return nil, fmt.Errorf("Bitcoin 地址校验失败: %w", err)
	}
	if _, raw := decoded.(*btcutil.AddressPubKey); raw {
		return nil, errors.New("请填写 Bitcoin 地址，不能使用原始公钥")
	}
	if !decoded.IsForNet(params) {
		return nil, fmt.Errorf("该地址不属于当前 Bitcoin 网络 (%s)", params.Name)
	}
	return &AddressValidationResult{Valid: true, DetectedChain: "BTC", Normalized: decoded.EncodeAddress()}, nil
}

func validateSOLAddress(addr string) (*AddressValidationResult, error) {
	pubKey, err := solana.PublicKeyFromBase58(addr)
	if err != nil {
		return nil, fmt.Errorf("Solana Base58 地址无效: %w", err)
	}
	if pubKey.IsZero() {
		return nil, errors.New("不能使用全零系统地址")
	}
	onCurve := pubKey.IsOnCurve()
	var warn string
	if !onCurve {
		warn = "检测到该地址为程序派生地址 (PDA，非普通钱包私钥账户)，向 PDA 直接转账可能导致资产无法提取"
	}
	return &AddressValidationResult{Valid: true, DetectedChain: "SOL", Normalized: pubKey.String(), IsPDA: !onCurve, Warning: warn}, nil
}
