package models

import (
	"context"
	"fmt"

	"github.com/VaalaCat/frp-panel/defs"
	"github.com/VaalaCat/frp-panel/utils/logger"
	"gorm.io/gorm"
)

type dbManagerImpl struct {
	DBs           map[string]map[string]*gorm.DB // map[db type]map[db role]*gorm.DB
	defaultDBType string
	logDBType     string
	debug         bool
}

// Init 初始化单核心库调用方使用的资源表。
func (dbm *dbManagerImpl) Init() {
	// 1. 迁移核心资源表。
	db := dbm.GetDefaultDB()
	if err := migrateCore(db); err != nil {
		logger.Logger(context.Background()).WithError(err).Fatal("cannot init core database")
	}
}

// InitSplit 分别迁移核心库和统计库。
func (dbm *dbManagerImpl) InitSplit() error {
	// 1. 迁移核心资源表。
	if err := migrateCore(dbm.GetDefaultDB()); err != nil {
		return fmt.Errorf("core (%s): %w", dbm.defaultDBType, err)
	}

	// 2. 迁移观测表。
	if err := migrateLogDB(dbm.GetLogDB()); err != nil {
		return fmt.Errorf("logdb (%s): migrate tables: %w", dbm.logDBType, err)
	}
	return nil
}

// migrateCore 初始化账户、Agent 和业务资源表，校验组网链路后迁移约束。
func migrateCore(db *gorm.DB) error {
	// 1. 按依赖顺序迁移资源表。
	for _, model := range []interface{ TableName() string }{
		&Agent{}, &FRPClient{}, &FRPClientProxy{}, &FRPClientVisitor{}, &FRPServer{},
		&User{}, &Cert{}, &Worker{}, &UserGroup{}, &WireGuard{}, &Network{}, &Endpoint{}, &SystemSetting{}, &APIToken{},
	} {
		if err := db.AutoMigrate(model); err != nil {
			return fmt.Errorf("migrate %s: %w", model.TableName(), err)
		}
	}

	// 2. 校验已有链路方向，再迁移链路表。
	if err := validateWireGuardLinkDirectionUniqueness(db); err != nil {
		return fmt.Errorf("validate wireguard link direction uniqueness: %w", err)
	}
	if err := db.AutoMigrate(&WireGuardLink{}); err != nil {
		return fmt.Errorf("migrate wireguard_links: %w", err)
	}
	return nil
}

// migrateLogDB 初始化 FRP 流量和 WireGuard 路由事件表。
func migrateLogDB(db *gorm.DB) error {
	// 1. 迁移观测表。
	return db.AutoMigrate(&FRPTraffic{}, &WGRouteEvent{})
}

func NewDBManager(defaultDBType string) *dbManagerImpl {
	dbs := map[string]map[string]*gorm.DB{}
	return &dbManagerImpl{
		DBs:           dbs,
		defaultDBType: defaultDBType,
	}
}

func (dbm *dbManagerImpl) GetDB(dbType string, dbRole string) *gorm.DB {
	return dbm.DBs[dbType][dbRole]
}

func (dbm *dbManagerImpl) SetDB(dbType string, dbRole string, db *gorm.DB) {
	if dbm.DBs[dbType] == nil {
		dbm.DBs[dbType] = map[string]*gorm.DB{}
	}
	dbm.DBs[dbType][dbRole] = db
	if dbRole == defs.DBRoleLogDB {
		dbm.logDBType = dbType
	}
}

func (dbm *dbManagerImpl) RemoveDB(dbType string, dbRole string) {
	if dbm.DBs[dbType] == nil {
		return
	}
	delete(dbm.DBs[dbType], dbRole)
}

// GetDefaultDB 取核心库连接并应用调试日志设置。
func (dbm *dbManagerImpl) GetDefaultDB() *gorm.DB {
	// 1. 读取核心库角色登记的连接。
	db := dbm.GetDB(dbm.defaultDBType, defs.DBRoleDefault)
	if dbm.debug {
		return db.Debug()
	}
	return db
}

// GetLogDB 取统计库连接并应用调试日志设置。
func (dbm *dbManagerImpl) GetLogDB() *gorm.DB {
	// 1. 按统计库登记的驱动取连接。
	db := dbm.GetDB(dbm.logDBType, defs.DBRoleLogDB)
	if dbm.debug {
		return db.Debug()
	}
	return db
}

func (dbm *dbManagerImpl) SetDebug(debug bool) {
	dbm.debug = debug
}
