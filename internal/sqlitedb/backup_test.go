package sqlitedb

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// A backup made with VACUUM INTO is consistent, encrypted, and opens with the key.
func TestBackupIsEncryptedCopy(t *testing.T) {
	dir := t.TempDir()
	db := open(t, filepath.Join(dir, "a.db"), testKey)
	if _, err := db.Exec(`CREATE TABLE t (v text); INSERT INTO t VALUES ('secret-value')`); err != nil {
		t.Fatal(err)
	}
	target := BackupURI(filepath.Join(dir, "b.db"), testKey)
	if _, err := db.Exec(`VACUUM INTO ?`, target); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "b.db"))
	if len(raw) == 0 || bytes.HasPrefix(raw, []byte("SQLite format 3")) || bytes.Contains(raw, []byte("secret-value")) {
		t.Fatal("backup is empty or readable without the key")
	}
	var v string
	if err := open(t, filepath.Join(dir, "b.db"), testKey).QueryRow(`SELECT v FROM t`).Scan(&v); err != nil || v != "secret-value" {
		t.Fatalf("reopen: %q %v", v, err)
	}
}
