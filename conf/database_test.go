package conf

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestResolveLogDatabase(t *testing.T) {
	for _, test := range []struct {
		name, coreType, coreDSN, logType, logDSN string
		want                                     DatabaseTarget
		wantError                                bool
	}{
		{name: "默认 SQLite", coreType: "sqlite3", coreDSN: "/data/frpp-v02/master.db?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)", want: DatabaseTarget{"sqlite3", "/data/frpp-v02/master-log.db?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"}},
		{name: "相对路径", coreType: "sqlite3", coreDSN: "data/master.sqlite?_pragma=foreign_keys(1)", want: DatabaseTarget{"sqlite3", "data/master-log.db?_pragma=foreign_keys(1)"}},
		{name: "SQLite URI", coreType: "sqlite3", coreDSN: "file:data/master.sqlite?mode=rwc&_pragma=foreign_keys(1)", want: DatabaseTarget{"sqlite3", "file:data/master-log.db?mode=rwc&_pragma=foreign_keys(1)"}},
		{name: "SQLite 内存库", coreType: "sqlite3", coreDSN: "file:core?mode=memory", want: DatabaseTarget{"sqlite3", ":memory:"}},
		{name: "MySQL 默认", coreType: "mysql", coreDSN: "user@/master", want: DatabaseTarget{"sqlite3", "/data/frpp-v02/master-log.db?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"}},
		{name: "PostgreSQL 默认", coreType: "postgres", coreDSN: "dbname=master", want: DatabaseTarget{"sqlite3", "/data/frpp-v02/master-log.db?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"}},
		{name: "沿用核心驱动", coreType: "mysql", coreDSN: "user@/master", logDSN: "user@/master_log", want: DatabaseTarget{"mysql", "user@/master_log"}},
		{name: "显式 SQLite 文件", coreType: "postgres", coreDSN: "dbname=master", logType: "sqlite3", logDSN: "other.db", want: DatabaseTarget{"sqlite3", "other.db"}},
		{name: "显式 SQLite 默认", coreType: "sqlite3", coreDSN: "other/core.db", logType: "sqlite3", want: DatabaseTarget{"sqlite3", "other/core-log.db"}},
		{name: "仅选 MySQL", coreType: "sqlite3", logType: "mysql", wantError: true},
		{name: "仅选 PostgreSQL", coreType: "sqlite3", logType: "postgres", wantError: true},
		{name: "未知驱动", coreType: "sqlite3", logType: "unknown", logDSN: "password=secret", wantError: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			// 1. 按核心与统计配置解析目标。
			var cfg Config
			cfg.DB.Type, cfg.DB.DSN = test.coreType, test.coreDSN
			cfg.DB.LogDBType, cfg.DB.LogDBDSN = test.logType, test.logDSN
			target, err := ResolveLogDatabase(cfg)
			if test.wantError {
				require.ErrorContains(t, err, "logdb")
				require.NotContains(t, err.Error(), "password=secret")
				return
			}
			require.NoError(t, err)
			require.Equal(t, test.want, target)
		})
	}
}

func TestLogDatabaseIdentity(t *testing.T) {
	absolute, err := filepath.Abs("data/master.db")
	require.NoError(t, err)

	for _, test := range []struct {
		name, dbType, coreDSN, logDSN string
		same                          bool
	}{
		{"绝对路径", "sqlite3", absolute, absolute, true},
		{"相对路径和查询参数", "sqlite3", "./data/master.db?_pragma=foreign_keys(1)", absolute + "?_pragma=journal_mode(WAL)", true},
		{"SQLite URI", "sqlite3", "file:" + absolute + "?mode=rwc", absolute, true},
		{"独立文件", "sqlite3", absolute, absolute + ".log", false},
		{"独立私有内存库", "sqlite3", ":memory:", ":memory:", false},
		{"同一 MySQL 库", "mysql", "user:secret@/master", "user:secret@/master", true},
		{"不同 MySQL 库", "mysql", "user:secret@/master", "user:secret@/master_log", false},
		{"同一 PostgreSQL 库", "postgres", "dbname=master", "dbname=master", true},
		{"不同 PostgreSQL 库", "postgres", "dbname=master", "dbname=master_log", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			// 1. 校验两个目标的数据库身份。
			var cfg Config
			cfg.DB.Type, cfg.DB.DSN, cfg.DB.LogDBDSN = test.dbType, test.coreDSN, test.logDSN
			_, err := ResolveLogDatabase(cfg)
			if test.same {
				require.ErrorContains(t, err, "logdb")
				require.NotContains(t, err.Error(), "secret")
				return
			}
			require.NoError(t, err)
		})
	}
}
