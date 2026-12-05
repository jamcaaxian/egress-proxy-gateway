package adminauth

import (
	"errors"
	"strings"
	"unicode"

	"golang.org/x/crypto/bcrypt"
)

const MinPasswordBytes = 12

func ValidUsername(name string) bool {
	return len(name) > 0 && len(name) <= 64 && strings.TrimSpace(name) == name &&
		strings.IndexFunc(name, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) < 0
}

func Hash(password string) (string, error) {
	if len(password) < MinPasswordBytes || len(password) > 72 || strings.TrimSpace(password) == "" {
		return "", errors.New("密码长度须为 12 到 72 字节")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(hash), err
}

// LegacyDefault recognizes accounts that still use the old built-in password.
func LegacyDefault(hash string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte("admin123")) == nil
}
