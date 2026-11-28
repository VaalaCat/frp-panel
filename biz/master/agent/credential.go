package agent

import (
	"crypto/rand"
	"encoding/hex"
)

func newAgentCredential() (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	// 使用小写十六进制，凭据不包含特殊字符。
	return hex.EncodeToString(raw[:]), nil
}
