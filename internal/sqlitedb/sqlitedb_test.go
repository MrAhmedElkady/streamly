package sqlitedb

import (
	"bytes"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "github.com/ncruces/go-sqlite3/driver"
)

const testKey = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

func open(t *testing.T, path, key string) *sql.DB {
	t.Helper()
	dsn, err := DSN(path, key)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite3", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestEncryptedFileRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "streamly.db")
	db := open(t, path, testKey)
	if _, err := db.Exec(`CREATE TABLE t (id text PRIMARY KEY, secret text, at datetime NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f','now')))`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO t (id, secret) VALUES ('a', 'rtmp-stream-key-plaintext')`); err != nil {
		t.Fatal(err)
	}
	var mode string
	if err := db.QueryRow(`PRAGMA journal_mode`).Scan(&mode); err != nil || mode != "wal" {
		t.Fatalf("journal_mode = %q, %v", mode, err)
	}
	if _, err := db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("SQLite format 3")) || bytes.Contains(raw, []byte("rtmp-stream-key")) {
		t.Fatal("database file is readable without the key")
	}

	var got string
	if err := open(t, path, testKey).QueryRow(`SELECT secret FROM t`).Scan(&got); err != nil || got != "rtmp-stream-key-plaintext" {
		t.Fatalf("reopen with key: %q, %v", got, err)
	}
	other := strings.Repeat("ab", 32)
	if err := open(t, path, other).QueryRow(`SELECT secret FROM t`).Scan(&got); err == nil {
		t.Fatal("opened with the wrong key")
	}
}

func TestTimesAreUTCFixedWidthAndComparable(t *testing.T) {
	db := open(t, filepath.Join(t.TempDir(), "x.db"), "")
	if _, err := db.Exec(`CREATE TABLE t (at datetime NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	cairo := time.FixedZone("EET", 2*3600)
	whole := time.Date(2026, 12, 8, 12, 0, 5, 0, cairo)       // 10:00:05 UTC
	frac := time.Date(2026, 12, 8, 10, 0, 5, 500e6, time.UTC) // later, has a fraction
	for _, v := range []time.Time{whole, frac} {
		if _, err := db.Exec(`INSERT INTO t VALUES (?)`, v); err != nil {
			t.Fatal(err)
		}
	}
	var stored string
	if err := db.QueryRow(`SELECT CAST(at AS text) FROM t ORDER BY at LIMIT 1`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != "2026-12-08 10:00:05.000" {
		t.Fatalf("stored %q", stored)
	}
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM t WHERE at > ?`, whole).Scan(&n); err != nil || n != 1 {
		t.Fatalf("comparison: %d, %v", n, err)
	}
	var back time.Time
	if err := db.QueryRow(`SELECT at FROM t ORDER BY at DESC LIMIT 1`).Scan(&back); err != nil || !back.Equal(frac) {
		t.Fatalf("scan back %v, %v", back, err)
	}
	var now string
	if err := db.QueryRow(`SELECT now()`).Scan(&now); err != nil || len(now) != len(TimeLayout) {
		t.Fatalf("now() = %q, %v", now, err)
	}
}

func TestForeignKeysEnforced(t *testing.T) {
	db := open(t, filepath.Join(t.TempDir(), "fk.db"), "")
	if _, err := db.Exec(`CREATE TABLE p (id text PRIMARY KEY); CREATE TABLE c (p text REFERENCES p (id))`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO c VALUES ('missing')`); err == nil {
		t.Fatal("foreign key not enforced")
	}
}

func TestDSNRejectsBadKey(t *testing.T) {
	if _, err := DSN("x.db", "short"); err != ErrBadKey {
		t.Fatalf("got %v", err)
	}
}
