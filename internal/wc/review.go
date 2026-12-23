package wc

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/ethereum/go-ethereum/common"
)

const SignReviewWindow = 2 * time.Minute

func Origin(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Hostname() == "" || strings.IndexFunc(u.Host, func(r rune) bool { return r > 127 }) >= 0 {
		return ""
	}
	return "https://" + u.Host
}

func ReviewSignRequest(ev SignRequestEvent, approvedAccount string, now time.Time) error {
	if ev.ReceivedAt.IsZero() {
		ev.ReceivedAt = now
	}
	if now.Sub(ev.ReceivedAt) > SignReviewWindow {
		return errors.New("签名请求已超过两分钟复核窗口")
	}
	if Origin(ev.PeerURL) == "" {
		return errors.New("无法显示安全的 DApp 来源，已拒绝签名")
	}
	if strings.TrimSpace(approvedAccount) == "" {
		return errors.New("未选择已批准账户")
	}
	if ev.ChainID == 0 {
		return errors.New("无法显示签名网络")
	}
	if len(ev.RawParams) > 32768 {
		return errors.New("请求超出显示限制")
	}
	if containsUnsafeJSONNumber(ev.RawParams) {
		return errors.New("签名内容包含无法安全显示的高精度数字")
	}
	if strings.TrimSpace(ev.Summary) == "" {
		return errors.New("无法安全显示签名内容")
	}
	return nil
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

func containsUnsafeJSONNumber(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return false
	}
	s := string(raw)
	inStr := false
	esc := false
	var num strings.Builder
	flush := func() bool {
		n := num.String()
		num.Reset()
		if n == "" {
			return false
		}
		if strings.ContainsAny(n, ".eE") && len(n) > 18 {
			return true
		}
		digits := 0
		for _, r := range n {
			if unicode.IsDigit(r) {
				digits++
			}
		}
		return digits > 21
	}
	for _, r := range s {
		if inStr {
			if esc {
				esc = false
				continue
			}
			if r == '\\' {
				esc = true
				continue
			}
			if r == '"' {
				inStr = false
			}
			continue
		}
		if r == '"' {
			if flush() {
				return true
			}
			inStr = true
			continue
		}
		if unicode.IsDigit(r) || r == '.' || r == 'e' || r == 'E' || r == '+' || r == '-' {
			num.WriteRune(r)
			continue
		}
		if flush() {
			return true
		}
	}
	return flush()
}
