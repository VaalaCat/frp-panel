package shared

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/VaalaCat/frp-panel/conf"
	"github.com/VaalaCat/frp-panel/defs"
	"github.com/glebarez/sqlite"
	"github.com/jackc/pgx/v5"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// checkSQLiteV1Database 在正式 DSN 的 journal_mode 等 PRAGMA 生效前只读检查已有文件。
func checkSQLiteV1Database(role string, target conf.DatabaseTarget) error {
	path := conf.SQLiteDatabasePath(target.DSN)
	if strings.HasPrefix(target.DSN, "file:") {
		path, _, _ = strings.Cut(path, "#")
		if strings.HasPrefix(path, "//localhost/") {
			path = strings.TrimPrefix(path, "//localhost")
		}
		var err error
		if path, err = url.PathUnescape(path); err != nil {
			return fmt.Errorf("%s (sqlite3): invalid database URI", role)
		}
	}
	path, err := filepath.EvalSymlinks(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("%s (sqlite3): resolve database file failed", role)
	}
	uri := url.URL{Path: filepath.ToSlash(path)}
	query := url.Values{"mode": {"ro"}}
	// 单文件快照直接读主文件；已有日志交给 SQLite 处理。
	_, walErr := os.Stat(path + "-wal")
	_, journalErr := os.Stat(path + "-journal")
	if errors.Is(walErr, os.ErrNotExist) && errors.Is(journalErr, os.ErrNotExist) {
		query.Set("immutable", "1")
	}
	probe, err := sql.Open(sqlite.DriverName, "file:"+uri.EscapedPath()+"?"+query.Encode())
	if err != nil {
		return fmt.Errorf("%s (sqlite3): open read-only database failed", role)
	}
	defer probe.Close()
	db, err := gorm.Open(sqlite.Dialector{Conn: probe}, &gorm.Config{Logger: logger.Discard})
	if err != nil {
		return fmt.Errorf("%s (sqlite3): open read-only database failed", role)
	}
	return checkV1Database(db, role, target)
}

// checkV1Database 检查 v1 的节点和代理表，包括已被 v2 部分迁移的库。
func checkV1Database(db *gorm.DB, role string, target conf.DatabaseTarget) error {
	tables, err := db.Migrator().GetTables()
	if err != nil {
		return fmt.Errorf("%s (%s): inspect database schema: %w", role, target.Type, err)
	}
	if !slices.Contains(tables, "clients") || !slices.Contains(tables, "servers") || !slices.Contains(tables, "proxy_config") {
		return nil
	}

	// 只输出库的位置。用户名、密码和连接参数都不进入提示。
	var location string
	switch target.Type {
	case defs.DBTypeSQLite3:
		location = conf.SQLiteDatabasePath(target.DSN)
	case defs.DBTypeMysql:
		cfg := db.Dialector.(*mysql.Dialector).DSNConfig
		location = fmt.Sprintf("%s(%s)/%s", cfg.Net, cfg.Addr, cfg.DBName)
	case defs.DBTypePostgres:
		cfg, err := pgx.ParseConfig(target.DSN)
		if err != nil {
			location = "PostgreSQL"
		} else {
			location = fmt.Sprintf("host=%s port=%d dbname=%s", cfg.Host, cfg.Port, cfg.Database)
		}
	}
	return &v1DatabaseError{location: location}
}

type v1DatabaseError struct {
	location string
}

func (e *v1DatabaseError) Error() string {
	_, dockerErr := os.Stat("/.dockerenv")
	_, containerErr := os.Stat("/run/.containerenv")
	_, systemd := os.LookupEnv("INVOCATION_ID")
	rollback := "Restore the v0.1.37 binary and restart Master."
	switch {
	case dockerErr == nil || containerErr == nil:
		rollback = "Pin the image to vaalacat/frp-panel:v0.1.37 and recreate the container.\n  With Docker Compose, update the image tag and run docker compose up -d."
	case systemd:
		unit := "<service-name>"
		restart := "systemctl restart "
		cgroups, _ := os.ReadFile("/proc/self/cgroup")
		for _, component := range strings.FieldsFunc(string(cgroups), func(r rune) bool { return r == '/' || r == '\n' }) {
			if strings.HasSuffix(component, ".service") {
				if strings.HasPrefix(unit, "user@") {
					restart = "systemctl --user restart "
				}
				unit = component
			}
		}
		rollback = "Restore the v0.1.37 binary, then run: " + restart + unit
	}
	return fmt.Sprintf(`Detected a v1 (v0.1.x) database: %s
This is frp-panel v2, which is incompatible with v1 databases. Startup stopped to protect your data. The database was not modified.

To upgrade to v2:
  Convert a copy of the database to v2 format before starting v2 with it. For SQLite, use the migration tool:
  https://vaalacat.github.io/frp-panel/en/v2/getting-started/migration

If the upgrade was accidental (for example, your container image updated to v2), roll back to v1 to keep using your original data:
  %s`, e.location, rollback)
}
