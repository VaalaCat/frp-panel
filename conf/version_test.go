package conf

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGetReleaseTag(t *testing.T) {
	original := ReleaseTag
	t.Cleanup(func() { ReleaseTag = original })
	ReleaseTag = "alpha"
	require.Equal(t, "alpha", GetReleaseTag())
	ReleaseTag = " \t"
	require.Equal(t, "alpha", GetReleaseTag())
	ReleaseTag = " v0.2.0 "
	require.Equal(t, "v0.2.0", GetReleaseTag())
}
