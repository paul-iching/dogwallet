package vault

import (
	"errors"
	"strings"
	"unicode/utf8"
)

const MinNewPasswordRunes = 12

var ErrPasswordTooShort = errors.New("解锁密码长度不能少于 12 位（首尾空白不计）")

func normalizePassword(password string) string {
	return strings.TrimSpace(password)
}

func passwordRuneCount(password string) int {
	return utf8.RuneCountInString(normalizePassword(password))
}

func validateNewPassword(password string) error {
	if !utf8.ValidString(password) {
		return errors.New("解锁密码不是合法 UTF-8")
	}
	if passwordRuneCount(password) < MinNewPasswordRunes {
		return ErrPasswordTooShort
	}
	return nil
}
