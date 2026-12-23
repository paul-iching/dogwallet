package wc

import (
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"time"
	"unicode"
)

const SignReviewWindow = 2 * time.Minute

func ReviewSignRequest(ev SignRequestEvent, approvedAccount string, now time.Time) error {
	if ev.ReceivedAt.IsZero() {
		ev.ReceivedAt = now
	}
	if now.Sub(ev.ReceivedAt) > SignReviewWindow {
		return errors.New("签名请求已超过两分钟复核窗口")
	}
	if strings.TrimSpace(ev.PeerURL) == "" {
		return errors.New("无法显示 DApp 来源，已拒绝签名")
	}
	u, err := url.Parse(ev.PeerURL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return errors.New("无法显示安全的 DApp 来源，已拒绝签名")
	}
	if u.Scheme != "https" {
		return errors.New("仅接受 HTTPS 来源的签名请求")
	}
	if strings.TrimSpace(approvedAccount) == "" {
		return errors.New("未选择已批准账户")
	}
	if ev.ChainID == 0 {
		return errors.New("无法显示签名网络")
	}
	if containsUnsafeJSONNumber(ev.RawParams) {
		return errors.New("签名内容包含无法安全显示的高精度数字")
	}
	if strings.TrimSpace(ev.Summary) == "" {
		return errors.New("无法安全显示签名内容")
	}
	return nil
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
