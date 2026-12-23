package wc

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestParseTypedDataRejectsUnsafeJSONNumber(t *testing.T) {
	raw := []byte(`["0xaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","{\"types\":{\"EIP712Domain\":[{\"name\":\"chainId\",\"type\":\"uint256\"}]},\"primaryType\":\"EIP712Domain\",\"domain\":{\"chainId\":1},\"message\":{\"n\":9007199254740993}}"]`)
	_, _, err := ParseSignTypedDataV4Params(raw, "0xaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", 1)
	if err == nil {
		t.Fatal("unsafe json number should be rejected")
	}
}

func TestParseTypedDataRequiresBoundChainID(t *testing.T) {
	permit := `{"types":{"Permit":[{"name":"value","type":"uint256"}]},"primaryType":"Permit","domain":{"name":"USDC"},"message":{"value":"1"}}`
	params, _ := json.Marshal([]string{"0xaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", permit})
	_, _, err := ParseSignTypedDataV4Params(params, "0xaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", 1)
	if err == nil || !strings.Contains(err.Error(), "网络") {
		t.Fatalf("unbound domain should fail, got %v", err)
	}
}
