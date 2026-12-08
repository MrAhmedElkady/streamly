package config

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/goravel/framework/contracts/database/driver"
	"github.com/goravel/framework/support/path"
	sqlitefacades "github.com/goravel/sqlite/facades"

	"streamly/app/facades"
	"streamly/internal/buildinfo"
	"streamly/internal/sqlitedb"
)

func init() {
	config := facades.Config()

	// One SQLite file, encrypted with DB_KEY. Nothing else to install.
	// A relative DB_DATABASE is relative to the app's base directory, not the
	// working directory, so tests and artisan open the same file.
	file := config.GetString("DB_DATABASE", "storage/streamly.db")
	if file != ":memory:" && !filepath.IsAbs(file) {
		file = path.Base(file)
	}
	key := config.GetString("DB_KEY", "")
	if buildinfo.LightCommand() {
		// version, healthcheck, agent: no database, no checks, no files.
		file, key = ":memory:", ""
	} else if key == "" {
		switch config.GetString("APP_ENV", "production") {
		case "local", "testing":
			// Development and CI may use a plain file.
		default:
			fmt.Fprintln(os.Stderr, "streamly: DB_KEY is not set. The database is encrypted with it;"+
				" generate one with `openssl rand -hex 32` (the installer does this for you).")
			os.Exit(1)
		}
	}
	dsn, err := sqlitedb.DSN(file, key)
	if err != nil {
		fmt.Fprintln(os.Stderr, "streamly: database config:", err)
		os.Exit(1)
	}

	config.Add("database", map[string]any{
		"default": "sqlite",
		"connections": map[string]any{
			"sqlite": map[string]any{
				"dsn":      dsn,
				"database": file,
				"singular": false,
				"prefix":   "",
				"via": func() (driver.Driver, error) {
					return sqlitefacades.Sqlite("sqlite")
				},
			},
		},
		// SQLite in WAL mode: many readers, one writer at a time. Writers wait
		// on busy_timeout (see internal/sqlitedb) instead of failing.
		"pool": map[string]any{
			"max_idle_conns":    4,
			"max_open_conns":    8,
			"conn_max_idletime": 3600,
			"conn_max_lifetime": 0,
		},
		// Unit: Millisecond
		"slow_threshold": 200,
		"migrations": map[string]any{
			"table": "migrations",
		},
	})
}
