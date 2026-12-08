// Package sqlitedb configures Streamly's database: one SQLite file, encrypted
// at rest with the Adiantum VFS (pure Go, no CGO, no external server).
//
// Times are stored as UTC text in a fixed-width layout ("2006-01-02
// 15:04:05.000"), the same layout SQLite's strftime('%Y-%m-%d %H:%M:%f')
// produces, so string comparison and ORDER BY follow time order.
package sqlitedb

import (
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ncruces/go-sqlite3"
	_ "github.com/ncruces/go-sqlite3/embed"
	_ "github.com/ncruces/go-sqlite3/vfs/adiantum"
)

// TimeLayout is how every timestamp is written to the database.
const TimeLayout = "2006-01-02 15:04:05.000"

// ErrBadKey means DB_KEY is not 64 hex characters.
var ErrBadKey = errors.New("DB_KEY must be 64 hex characters (generate one with: openssl rand -hex 32)")

func init() {
	// SQL helpers every connection gets. now() keeps queries readable and
	// returns the same layout the driver writes.
	// now_plus(s) and ago(s) replace Postgres interval arithmetic.
	sqlite3.AutoExtension(func(c *sqlite3.Conn) error {
		return errors.Join(
			c.CreateFunction("now", 0, 0, func(ctx sqlite3.Context, _ ...sqlite3.Value) {
				ctx.ResultText(Now())
			}),
			c.CreateFunction("now_plus", 1, 0, func(ctx sqlite3.Context, arg ...sqlite3.Value) {
				ctx.ResultText(Format(time.Now().Add(time.Duration(arg[0].Float() * float64(time.Second)))))
			}),
			c.CreateFunction("ago", 1, 0, func(ctx sqlite3.Context, arg ...sqlite3.Value) {
				ctx.ResultText(Format(time.Now().Add(-time.Duration(arg[0].Float() * float64(time.Second)))))
			}),
		)
	})
}

// Now is the current time in the database layout.
func Now() string { return Format(time.Now()) }

// Format renders t in the database layout (UTC).
func Format(t time.Time) string { return t.UTC().Format(TimeLayout) }

// ValidKey reports whether key is usable as an Adiantum hex key.
func ValidKey(key string) error {
	if b, err := hex.DecodeString(key); err != nil || len(b) != 32 {
		return ErrBadKey
	}
	return nil
}

// DSN builds the connection string for the database file at path.
// An empty key opens the file unencrypted (tests only).
func DSN(path, key string) (string, error) {
	if path == "" {
		return "", errors.New("DB_DATABASE is empty: set it to the database file path")
	}
	if path != ":memory:" {
		abs, err := filepath.Abs(path)
		if err != nil {
			return "", err
		}
		if err := os.MkdirAll(filepath.Dir(abs), 0o750); err != nil {
			return "", fmt.Errorf("create database directory: %w", err)
		}
		path = abs
	}
	q := url.Values{}
	if key != "" {
		if err := ValidKey(key); err != nil {
			return "", err
		}
		q.Set("vfs", "adiantum")
		q.Set("hexkey", key)
	}
	q.Set("_timefmt", TimeLayout)
	q.Set("_txlock", "immediate")
	q.Add("_pragma", "busy_timeout(10000)")
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_pragma", "journal_mode(wal)")
	q.Add("_pragma", "synchronous(normal)")
	q.Add("_pragma", "temp_store(memory)")
	return "file:" + (&url.URL{Path: path}).EscapedPath() + "?" + q.Encode(), nil
}

// IsUnique reports whether err is a UNIQUE violation on target: "table.column"
// for a column index, or the index name for an expression index (that is how
// SQLite names them in the error).
func IsUnique(err error, target string) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "UNIQUE constraint failed") && strings.Contains(msg, target)
}

// BackupURI is the target for `VACUUM INTO ?`: a consistent copy of the live
// database, encrypted with the same key (plain when key is empty).
func BackupURI(path, key string) string {
	q := url.Values{}
	if key != "" {
		q.Set("vfs", "adiantum")
		q.Set("hexkey", key)
	}
	u := "file:" + (&url.URL{Path: path}).EscapedPath()
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	return u
}
