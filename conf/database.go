package conf

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/VaalaCat/frp-panel/defs"
)

const defaultLogSQLiteDSN = "/data/frpp-v02/master-log.db?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"

// DatabaseTarget 保存一个数据库连接的驱动和 DSN。
type DatabaseTarget struct {
	Type string
	DSN  string
}

// ResolveLogDatabase 派生统计库目标并校验它与核心库的身份。
func ResolveLogDatabase(cfg Config) (DatabaseTarget, error) {
	// 1. 按显式配置和核心库驱动选择统计库驱动。
	core := DatabaseTarget{Type: cfg.DB.Type, DSN: cfg.DB.DSN}
	target := DatabaseTarget{Type: cfg.DB.LogDBType, DSN: cfg.DB.LogDBDSN}
	if target.Type == "" {
		target.Type = defs.DBTypeSQLite3
		if target.DSN != "" {
			target.Type = core.Type
		}
	}

	// 2. 补齐统计库默认 DSN。
	switch target.Type {
	case defs.DBTypeSQLite3:
		if target.DSN == "" {
			target.DSN = defaultLogDatabaseDSN(core)
		}
	case defs.DBTypeMysql, defs.DBTypePostgres:
		if target.DSN == "" {
			return DatabaseTarget{}, fmt.Errorf("logdb (%s): DSN is required", target.Type)
		}
	default:
		return DatabaseTarget{}, fmt.Errorf("logdb: unsupported database driver")
	}

	// 3. 校验两个目标是否会访问同一数据库。
	if core.Type == target.Type {
		same, err := sameDatabase(core, target)
		if err != nil {
			return DatabaseTarget{}, fmt.Errorf("logdb (%s): could not resolve database paths", target.Type)
		}
		if same {
			return DatabaseTarget{}, fmt.Errorf("logdb (%s): target matches core database", target.Type)
		}
	}
	return target, nil
}

// defaultLogDatabaseDSN 根据核心库落点派生 SQLite 统计库的 DSN。
func defaultLogDatabaseDSN(core DatabaseTarget) string {
	// 1. 选择服务型核心库和内存核心库对应的默认值。
	if core.Type != defs.DBTypeSQLite3 {
		return defaultLogSQLiteDSN
	}
	if SQLiteDatabasePath(core.DSN) == "" {
		return ":memory:"
	}

	// 2. 替换文件扩展名，保留目录、URI 前缀和查询参数。
	path, query, hasQuery := strings.Cut(core.DSN, "?")
	dsn := strings.TrimSuffix(path, filepath.Ext(path)) + "-log.db"
	if hasQuery {
		dsn += "?" + query
	}
	return dsn
}

// SQLiteDatabasePath 提取 SQLite 的文件路径，内存库返回空路径。
func SQLiteDatabasePath(dsn string) string {
	// 1. 去掉查询参数，识别内存库和文件 URI。
	path, query, _ := strings.Cut(dsn, "?")
	if strings.HasPrefix(path, "file:") && strings.Contains("&"+query+"&", "&mode=memory&") {
		return ""
	}
	path = strings.TrimPrefix(path, "file:")
	if path == ":memory:" {
		return ""
	}
	return path
}

// sameDatabase 两个同驱动的目标是否相同？
func sameDatabase(core, target DatabaseTarget) (bool, error) {
	// 1. 服务型数据库直接比较 DSN。
	if core.Type != defs.DBTypeSQLite3 {
		return core.DSN == target.DSN, nil
	}

	// 2. 磁盘 SQLite 比较去掉查询参数后的绝对路径。
	corePath, logPath := SQLiteDatabasePath(core.DSN), SQLiteDatabasePath(target.DSN)
	if corePath == "" || logPath == "" {
		return false, nil
	}
	corePath, err := filepath.Abs(corePath)
	if err != nil {
		return false, err
	}
	logPath, err = filepath.Abs(logPath)
	return corePath == logPath, err
}
