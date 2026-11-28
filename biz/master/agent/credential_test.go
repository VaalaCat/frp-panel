package agent

import (
	"encoding/hex"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNewAgentCredential(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 3; i++ {
		secret, err := newAgentCredential()
		require.NoError(t, err)
		// 凭据只包含小写字母 a-f 和数字。
		require.Regexp(t, `^[0-9a-f]{64}$`, secret)
		raw, err := hex.DecodeString(secret)
		require.NoError(t, err)
		require.Len(t, raw, 32)
		require.False(t, seen[secret])
		seen[secret] = true
	}
}
