package apitoken

import (
	"context"
	"testing"
	"time"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/VaalaCat/frp-panel/services/dao"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestAPITokenCache(t *testing.T) {
	// 1. 保存一枚有效期两分钟的令牌。
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	pool.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, pool.Close()) })
	require.NoError(t, db.AutoMigrate(&models.APIToken{}))
	manager := models.NewDBManager(defs.DBTypeSQLite3)
	manager.SetDB(defs.DBTypeSQLite3, defs.DBRoleDefault, db)
	instance := app.NewApp()
	instance.SetDBManager(manager)
	ctx := app.NewContext(context.Background(), instance)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	expiresAt := now.Add(2 * time.Minute)
	plaintext := "frpp_sidecar"
	token := models.APIToken{
		ID:        "sidecar",
		TokenHash: HashAPIToken(plaintext),
		ExpiresAt: &expiresAt,
	}
	require.NoError(t, db.Create(&token).Error)

	// 2. 冷读、热读和进程重启均使用已记录的最近使用时间。
	cache := NewAPITokenCache()
	for _, seconds := range []int{0, 59, 60} {
		got, err := cache.Authenticate(ctx, plaintext, now.Add(time.Duration(seconds)*time.Second))
		require.NoError(t, err)
		require.Equal(t, token.ID, got.ID)
		stored, err := dao.NewQuery(ctx).GetAPITokenByHash(token.TokenHash)
		require.NoError(t, err)
		require.True(t, stored.LastUsedAt.Equal(now.Add(time.Duration(seconds/60)*time.Minute)))
		if seconds == 59 {
			_, err := NewAPITokenCache().Authenticate(ctx, plaintext, now.Add(59*time.Second))
			require.NoError(t, err)
		}
	}

	// 3. 命中缓存的令牌也在到期时被拒绝。
	_, err = cache.Authenticate(ctx, plaintext, expiresAt)
	require.Error(t, err)
	require.Zero(t, cache.tokens.Len())
	// 4. 缓存未命中时拒绝数据库中已撤销的令牌。
	require.NoError(t, db.Model(&token).Update("revoked_at", now).Error)
	_, err = cache.Authenticate(ctx, plaintext, now.Add(time.Minute))
	require.Error(t, err)
}
