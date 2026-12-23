package wc

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/ethereum/go-ethereum/common"
)

// Peer metadata is self-reported. Display the parsed origin separately.
func Origin(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Hostname() == "" || strings.IndexFunc(u.Host, func(r rune) bool { return r > 127 }) >= 0 {
		return ""
	}
	return "https://" + u.Host
}

func chainNumber(s string) uint64 {
	v, err := strconv.ParseUint(strings.TrimPrefix(s, "eip155:"), 10, 64)
	if err != nil || fmt.Sprintf("eip155:%d", v) != s {
		return 0
	}
	return v
}

func personalMessage(raw json.RawMessage, owner string) ([]byte, error) {
	var parts []string
	if json.Unmarshal(raw, &parts) != nil || len(parts) != 2 || !common.IsHexAddress(owner) || !strings.EqualFold(parts[1], owner) {
		return nil, errors.New("签名地址与账户不匹配")
	}
	msg := []byte(parts[0])
	if strings.HasPrefix(parts[0], "0x") {
		var err error
		msg, err = hex.DecodeString(parts[0][2:])
		if err != nil {
			return nil, errors.New("消息编码无效")
		}
	}
	if len(msg) == 0 || !utf8.Valid(msg) || strings.IndexFunc(string(msg), func(r rune) bool {
		return unicode.Is(unicode.Cf, r) || unicode.IsControl(r) && r != '\n' && r != '\t' && r != '\r'
	}) >= 0 {
		return nil, errors.New("无法安全显示签名内容")
	}
	return msg, nil
}

func (c *Client) Review(req SignRequestEvent, owner string) (origin, content string, err error) {
	c.mu.Lock()
	sess := c.sessions[req.SessionTopic]
	c.mu.Unlock()
	if !req.ExpiresAt.IsZero() && !time.Now().Before(req.ExpiresAt) {
		return "", "", errors.New("签名请求已过期")
	}
	if sess == nil || sess.Expiry <= time.Now().Unix() || req.ChainID == 0 || Origin(sess.PeerURL) == "" {
		return "", "", errors.New("会话已失效或来源无法识别")
	}
	allowed := false
	for _, acct := range sess.ApprovedAccts {
		if strings.EqualFold(acct, fmt.Sprintf("eip155:%d:%s", req.ChainID, owner)) {
			allowed = true
			break
		}
	}
	if !allowed || len(req.RawParams) > 32768 {
		return "", "", errors.New("账户或网络未授权，或请求超出显示限制")
	}
	origin = Origin(sess.PeerURL)
	switch req.Method {
	case "personal_sign":
		msg, e := personalMessage(req.RawParams, owner)
		if e != nil {
			return origin, "", e
		}
		return origin, string(msg), nil
	case "eth_signTypedData_v4":
		td, preview, e := ParseSignTypedDataV4Params(req.RawParams, owner, req.ChainID)
		if e != nil || preview.DomainChainID != req.ChainID {
			return origin, "", errors.New("结构化签名内容或域网络不匹配")
		}
		data, e := json.MarshalIndent(td, "", "  ")
		if len(data) > 65536 || strings.IndexFunc(string(data), func(r rune) bool { return unicode.Is(unicode.Cf, r) }) >= 0 {
			return origin, "", errors.New("结构化签名无法安全显示")
		}
		return origin, string(data), e
	default:
		return origin, "", errors.New("该请求类型暂不支持签名")
	}
}
