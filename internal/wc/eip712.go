package wc

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/signer/core/apitypes"
)

type TypedDataPreview struct {
	SignerAddress     string
	PrimaryType       string
	DomainName        string
	DomainVersion     string
	DomainChainID     uint64
	VerifyingContract string
	DigestHex         string
	MessageJSON       string
}

func ParseSignTypedDataV4Params(rawParams json.RawMessage, expectedSignerHex string, expectedChainID uint64) (*apitypes.TypedData, *TypedDataPreview, error) {
	var rawTuple []json.RawMessage
	if err := json.Unmarshal(rawParams, &rawTuple); err != nil || len(rawTuple) < 2 {
		return nil, nil, errors.New("eth_signTypedData_v4 参数格式无效")
	}
	var reqAddr string
	if err := json.Unmarshal(rawTuple[0], &reqAddr); err != nil || !common.IsHexAddress(reqAddr) {
		return nil, nil, errors.New("签名地址无效")
	}
	if expectedSignerHex != "" && !strings.EqualFold(common.HexToAddress(reqAddr).Hex(), common.HexToAddress(expectedSignerHex).Hex()) {
		return nil, nil, fmt.Errorf("签名请求地址 (%s) 与当前账户 (%s) 不匹配", reqAddr, expectedSignerHex)
	}

	var tdBytes []byte
	var asStr string
	if err := json.Unmarshal(rawTuple[1], &asStr); err == nil {
		tdBytes = []byte(asStr)
	} else {
		tdBytes = rawTuple[1]
	}

	var td apitypes.TypedData
	if err := json.Unmarshal(tdBytes, &td); err != nil {
		return nil, nil, err
	}
	if _, exists := td.Types["EIP712Domain"]; !exists {
		var dt []apitypes.Type
		if td.Domain.Name != "" {
			dt = append(dt, apitypes.Type{Name: "name", Type: "string"})
		}
		if td.Domain.Version != "" {
			dt = append(dt, apitypes.Type{Name: "version", Type: "string"})
		}
		if td.Domain.ChainId != nil {
			dt = append(dt, apitypes.Type{Name: "chainId", Type: "uint256"})
		}
		if td.Domain.VerifyingContract != "" {
			dt = append(dt, apitypes.Type{Name: "verifyingContract", Type: "address"})
		}
		td.Types["EIP712Domain"] = dt
	}

	var domainChainID uint64
	if td.Domain.ChainId != nil {
		domainChainID = (*big.Int)(td.Domain.ChainId).Uint64()
		if expectedChainID > 0 && domainChainID != 0 && domainChainID != expectedChainID {
			return nil, nil, fmt.Errorf("EIP-712 链 ID (%d) 与当前会话网络 (%d) 不一致，已拦截", domainChainID, expectedChainID)
		}
	}

	digest, _, err := apitypes.TypedDataAndHash(td)
	if err != nil {
		return nil, nil, err
	}
	prettyMsg, _ := json.MarshalIndent(td.Message, "", "  ")
	return &td, &TypedDataPreview{
		SignerAddress: common.HexToAddress(reqAddr).Hex(), PrimaryType: td.PrimaryType,
		DomainName: td.Domain.Name, DomainVersion: td.Domain.Version, DomainChainID: domainChainID,
		VerifyingContract: td.Domain.VerifyingContract, DigestHex: "0x" + hex.EncodeToString(digest),
		MessageJSON: string(prettyMsg),
	}, nil
}

func SignTypedDataV4(typedData *apitypes.TypedData, privHex string) (string, error) {
	digest, _, err := apitypes.TypedDataAndHash(*typedData)
	if err != nil {
		return "", err
	}
	privBytes, err := hex.DecodeString(strings.TrimPrefix(privHex, "0x"))
	if err != nil {
		return "", err
	}
	defer clear(privBytes)
	ecdsaKey, err := crypto.ToECDSA(privBytes)
	if err != nil {
		return "", err
	}
	sig, err := crypto.Sign(digest, ecdsaKey)
	if err != nil {
		return "", err
	}
	if sig[64] < 27 {
		sig[64] += 27
	}
	return hexutil.Encode(sig), nil
}

func (c *Client) HandleSignTypedDataV4(req SignRequestEvent, expectedSignerHex, privHex string) (string, error) {
	td, _, err := ParseSignTypedDataV4Params(req.RawParams, expectedSignerHex, req.ChainID)
	if err != nil {
		return "", err
	}
	sigHex, err := SignTypedDataV4(td, privHex)
	if err != nil {
		return "", err
	}
	return sigHex, c.RespondSessionRequest(req.SessionTopic, req.RequestID, sigHex)
}
