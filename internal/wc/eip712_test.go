package wc

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/crypto"
)

func TestERC20Permit_SignAndEcrecover(t *testing.T) {
	privKey, _ := crypto.HexToECDSA("ac0974bec39a17e36ba4a6b4d238ff944bacb478cbed5efcae784d7bf4f2ff80")
	privHex := hex.EncodeToString(crypto.FromECDSA(privKey))
	expectedAddr := crypto.PubkeyToAddress(privKey.PublicKey)

	permitJSON := fmt.Sprintf(`{
		"types":{"EIP712Domain":[{"name":"name","type":"string"},{"name":"chainId","type":"uint256"}],"Permit":[{"name":"owner","type":"address"},{"name":"value","type":"uint256"}]},
		"primaryType":"Permit","domain":{"name":"USDC","chainId":1},"message":{"owner":"%s","value":"1000"}
	}`, expectedAddr.Hex())

	paramsTuple, _ := json.Marshal([]string{expectedAddr.Hex(), permitJSON})
	td, preview, err := ParseSignTypedDataV4Params(paramsTuple, expectedAddr.Hex(), 1)
	if err != nil {
		t.Fatalf("ParseSignTypedDataV4Params 失败: %v", err)
	}
	if _, e := signTypedData(td, privHex, "0x"+strings.Repeat("1", 40)); e == nil {
		t.Fatal("accepted wrong signing key")
	}
	for _, bad := range []string{strings.Replace(permitJSON, `"1000"`, `9007199254740993`, 1), strings.Replace(permitJSON, `"name":"chainId"`, `"name":"other"`, 1)} {
		tuple, _ := json.Marshal([]string{expectedAddr.Hex(), bad})
		if _, _, e := ParseSignTypedDataV4Params(tuple, expectedAddr.Hex(), 1); e == nil {
			t.Fatal("unsafe typed data accepted")
		}
	}
	sigHex, err := SignTypedDataV4(td, privHex)
	if err != nil {
		t.Fatalf("SignTypedDataV4 失败: %v", err)
	}

	digest, _ := hexutil.Decode(preview.DigestHex)
	sig, _ := hexutil.Decode(sigHex)
	sig[64] -= 27
	pub, err := crypto.SigToPub(digest, sig)
	if err != nil || crypto.PubkeyToAddress(*pub) != expectedAddr {
		t.Fatalf("ecrecover 地址还原失败: %v", err)
	}
}
