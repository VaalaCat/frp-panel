package utils

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSyncMapDeleteIf(t *testing.T) {
	t.Run("matching value is deleted", func(t *testing.T) {
		var values SyncMap[string, *int]
		value := 1
		values.Store("key", &value)

		require.True(t, values.DeleteIf("key", func(current *int) bool { return current == &value }))
		_, ok := values.Load("key")
		require.False(t, ok)
	})

	t.Run("mismatched value is preserved", func(t *testing.T) {
		var values SyncMap[string, *int]
		current, replacement := 1, 2
		values.Store("key", &replacement)

		require.False(t, values.DeleteIf("key", func(value *int) bool { return value == &current }))
		stored, ok := values.Load("key")
		require.True(t, ok)
		require.Same(t, &replacement, stored)
	})

	t.Run("missing key does not call predicate", func(t *testing.T) {
		var values SyncMap[string, *int]
		called := false

		require.False(t, values.DeleteIf("missing", func(*int) bool {
			called = true
			return true
		}))
		require.False(t, called)
	})
}
