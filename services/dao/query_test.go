package dao

import (
	"context"
	"testing"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/models"
	"github.com/VaalaCat/frp-panel/services/app"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

// newDaoTestCtx 建内存 sqlite + app.Context,userInfo 固定 UserID=1/TenantID=1。
func newDaoTestCtx(t *testing.T) (*app.Context, models.UserInfo) {
	t.Helper()
	memDB, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if sqlDB, err := memDB.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	if err := memDB.AutoMigrate(&models.Network{}, &models.WireGuard{}, &models.Endpoint{}, &models.WireGuardLink{}); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	dbm := models.NewDBManager(defs.DBTypeSQLite3)
	dbm.SetDB(defs.DBTypeSQLite3, defs.DBRoleDefault, memDB)
	appInstance := app.NewApp()
	appInstance.SetDBManager(dbm)
	userInfo := &models.UserEntity{UserID: 1, TenantID: 1}
	ctx := app.NewContext(context.WithValue(context.Background(), defs.UserInfoKey, userInfo), appInstance)
	return ctx, userInfo
}
