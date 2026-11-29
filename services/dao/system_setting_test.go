package dao

import (
	"testing"

	"github.com/VaalaCat/frp-panel/models"
	"github.com/stretchr/testify/require"
)

func TestRuntimeConfigRoundTrip(t *testing.T) {
	// 1. 读取空表并写入按顺序排列的请求头。
	ctx, _ := newDaoTestCtx(t)
	db := ctx.GetApp().GetDBManager().GetDefaultDB()
	require.NoError(t, db.AutoMigrate(&models.SystemSetting{}))
	query, mutation := NewQuery(ctx), NewMutation(ctx)
	cfg, err := query.GetRuntimeConfig(ctx)
	require.NoError(t, err)
	require.Zero(t, cfg)
	initial := models.RuntimeConfig{
		ClientIPHeaders: []string{"EO-Connecting-IP", "X-Real-IP"},
		AgentReleaseTag: "alpha",
		GeoIPDBURL:      "https://example.com/city.mmdb.gz",
	}
	require.NoError(t, mutation.SaveRuntimeConfig(ctx, initial))
	cfg, err = query.GetRuntimeConfig(ctx)
	require.NoError(t, err)
	require.Equal(t, initial, cfg)

	// 2. 更新同一行并保留应用不认识的设置。
	require.NoError(t, db.Create(&models.SystemSetting{Key: "unknown", Value: "invalid"}).Error)
	updated := models.RuntimeConfig{ClientIPHeaders: []string{"CF-Connecting-IP"}, AgentReleaseTag: "v0.2.0"}
	require.NoError(t, mutation.SaveRuntimeConfig(ctx, updated))
	cfg, err = query.GetRuntimeConfig(ctx)
	require.NoError(t, err)
	require.Equal(t, updated, cfg)
	var row models.SystemSetting
	require.NoError(t, db.Where(&models.SystemSetting{Key: "client_ip_headers"}).First(&row).Error)
	require.JSONEq(t, `["CF-Connecting-IP"]`, row.Value)
	require.False(t, row.UpdatedAt.IsZero())

	// 3. 类型错误的 KV 行不会留下部分解码值，也不会阻断加载。
	require.NoError(t, db.Model(&row).Update("value", `["X-Real-IP",42]`).Error)
	cfg, err = query.GetRuntimeConfig(ctx)
	require.NoError(t, err)
	require.Equal(t, models.RuntimeConfig{AgentReleaseTag: "v0.2.0"}, cfg)
	var tagRow models.SystemSetting
	require.NoError(t, db.Where(&models.SystemSetting{Key: "agent_release_tag"}).First(&tagRow).Error)
	require.JSONEq(t, `"v0.2.0"`, tagRow.Value)
}
