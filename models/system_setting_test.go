package models_test

import (
	"testing"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/stretchr/testify/require"
)

func TestRuntimeConfigClone(t *testing.T) {
	// 1. 拷贝后的列表可以独立修改。
	original := models.RuntimeConfig{ClientIPHeaders: []string{"X-Real-IP", "X-Forwarded-For"}, AgentReleaseTag: "v0.2.0"}
	cloned := original.Clone()
	require.Equal(t, original, cloned)
	cloned.ClientIPHeaders[0] = "CF-Connecting-IP"
	require.Equal(t, "X-Real-IP", original.ClientIPHeaders[0])
	require.Equal(t, models.RuntimeConfig{}, (models.RuntimeConfig{}).Clone())
}
