package services

import (
	"archive/tar"
	"compress/gzip"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"streamly/app/facades"
	"streamly/internal/backup"
	"streamly/internal/buildinfo"
	"streamly/internal/sqlitedb"
)

// Full backups: everything in the panel — accounts (with their password
// hashes, roles, plans, teams, API tokens), settings, sources, destinations
// (with stream keys), broadcasts, schedules, overlays, media, notification
// channels and Telegram links — in one passphrase-encrypted file. Secrets
// are decrypted inside the file and sealed again with the target server's
// key on restore, so a backup moves to a new server.
//
// Not included: run history, logs, statistics, the audit log and sessions;
// remote streaming servers (broadcasts come back on the main server); and
// IPTV playlist contents — with IncludeIPTV, playlists added by URL come
// back as their link (endpoint) and download again.

const backupFormat = "streamly.backup/v1"

const backupJSON = "streamly-backup.json"

type BackupOptions struct {
	Media bool `json:"media"` // include media files (images, videos, fonts)
	IPTV  bool `json:"iptv"`  // include IPTV playlists as their links
	// allIPTV: every playlist (uploaded ones too); a migration then copies
	// their contents from the old server.
	allIPTV bool
}

type BackupManifest struct {
	Format     string           `json:"format"`
	CreatedAt  time.Time        `json:"created_at"`
	Version    string           `json:"version"`
	Migrations []string         `json:"migrations"`
	Options    BackupOptions    `json:"options"`
	Counts     map[string]int   `json:"counts"`
	Tables     map[string][]row `json:"tables"`
}

type row = map[string]any

// backupTables are exported and restored in this order (parents first).
var backupTables = []string{
	"plans", "users", "user_roles", "api_tokens", "encoding_profiles", "system_settings",
	"media_folders", "media_assets", "overlay_templates", "overlay_elements", "playlists", "playlist_items",
	"sources", "destinations", "broadcasts", "broadcast_sources", "broadcast_destinations", "broadcast_schedules",
	"notification_channels", "notification_rules", "telegram_links", "iptv_playlists",
}

// sealed columns hold secrets encrypted with this server's key.
var sealedColumns = map[string][2]string{
	"sources":               {"secret_ciphertext", "secret_key_version"},
	"destinations":          {"stream_key_ciphertext", "stream_key_key_version"},
	"notification_channels": {"config_ciphertext", "config_key_version"},
}

const plainKey = "__secret"

func sqlDB() (*sql.DB, error) { return facades.Orm().DB() }

// queryRows reads a whole query as maps, with times in the database's text
// layout and bytes as strings.
func queryRows(db *sql.DB, q string, args ...any) ([]row, error) {
	rs, err := db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	cols, err := rs.Columns()
	if err != nil {
		return nil, err
	}
	var out []row
	for rs.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rs.Scan(ptrs...); err != nil {
			return nil, err
		}
		r := row{}
		for i, c := range cols {
			switch v := vals[i].(type) {
			case time.Time:
				r[c] = sqlitedb.Format(v)
			case []byte:
				r[c] = string(v)
			default:
				r[c] = v
			}
		}
		out = append(out, r)
	}
	return out, rs.Err()
}

func appliedMigrations(db *sql.DB) []string {
	var out []string
	rs, err := db.Query(`SELECT migration FROM migrations ORDER BY migration`)
	if err != nil {
		return out
	}
	defer rs.Close()
	for rs.Next() {
		var m string
		if rs.Scan(&m) == nil {
			out = append(out, m)
		}
	}
	return out
}

func exportTable(db *sql.DB, table string, opts BackupOptions) ([]row, error) {
	switch table {
	case "user_roles":
		return queryRows(db, `SELECT ur.user_id, r.name AS role FROM user_roles ur JOIN roles r ON r.id = ur.role_id`)
	case "iptv_playlists":
		if !opts.IPTV {
			return nil, nil
		}
		// The link only: contents download again on restore.
		q := `SELECT id, name, origin, url, user_agent, created_by, owner_id, created_at, updated_at FROM iptv_playlists`
		if !opts.allIPTV {
			q += ` WHERE origin = 'url'`
		}
		return queryRows(db, q)
	case "users":
		return queryRows(db, `SELECT * FROM users`)
	case "system_settings":
		rows, err := queryRows(db, `SELECT key, value FROM system_settings`)
		for _, r := range rows {
			unsealSetting(r)
		}
		return rows, err
	}
	rows, err := queryRows(db, `SELECT * FROM `+table)
	if err != nil {
		return nil, err
	}
	if cols, ok := sealedColumns[table]; ok {
		for _, r := range rows {
			ct, _ := r[cols[0]].(string)
			if ct != "" {
				ver := toInt16(r[cols[1]])
				plain, err := Open(ct, ver)
				if err != nil {
					return nil, fmt.Errorf("%s %v: can't decrypt a secret: %w", table, r["id"], err)
				}
				r[plainKey] = plain
			}
			delete(r, cols[0])
			delete(r, cols[1])
		}
	}
	return rows, nil
}

func toInt16(v any) int16 {
	switch n := v.(type) {
	case int64:
		return int16(n)
	case float64:
		return int16(n)
	case json.Number:
		i, _ := n.Int64()
		return int16(i)
	}
	return 0
}

// Secrets inside settings: the Telegram bot token and the SMTP password.
func unsealSetting(r row) {
	key, _ := r["key"].(string)
	raw, _ := r["value"].(string)
	var m map[string]any
	if json.Unmarshal([]byte(raw), &m) != nil {
		return
	}
	switch key {
	case botSettingKey:
		if ct, _ := m["ciphertext"].(string); ct != "" {
			if t, err := Open(ct, toInt16(m["version"])); err == nil {
				m["token"] = t
			}
		}
		delete(m, "ciphertext")
		delete(m, "version")
	case mailSettingKey:
		if ct, _ := m["password_ciphertext"].(string); ct != "" {
			if p, err := Open(ct, toInt16(m["password_version"])); err == nil {
				m["password"] = p
			}
		}
		delete(m, "password_ciphertext")
		delete(m, "password_version")
	default:
		return
	}
	b, _ := json.Marshal(m)
	r["value"] = string(b)
}

func resealSetting(r row) error {
	key, _ := r["key"].(string)
	raw, _ := r["value"].(string)
	var m map[string]any
	if json.Unmarshal([]byte(raw), &m) != nil {
		return nil
	}
	switch key {
	case botSettingKey:
		if t, _ := m["token"].(string); t != "" {
			ct, v, err := Seal(t)
			if err != nil {
				return err
			}
			m["ciphertext"], m["version"] = ct, v
		}
		delete(m, "token")
	case mailSettingKey:
		if p, _ := m["password"].(string); p != "" {
			ct, v, err := Seal(p)
			if err != nil {
				return err
			}
			m["password_ciphertext"], m["password_version"] = ct, v
		}
		delete(m, "password")
	default:
		return nil
	}
	b, _ := json.Marshal(m)
	r["value"] = string(b)
	return nil
}

// ExportBackup writes an encrypted backup to w.
func ExportBackup(w io.Writer, passphrase string, opts BackupOptions) (*BackupManifest, error) {
	if len(passphrase) < 10 {
		return nil, fieldError("passphrase", "Use a passphrase of at least 10 characters; you'll need it to restore.")
	}
	db, err := sqlDB()
	if err != nil {
		return nil, err
	}
	m := &BackupManifest{Format: backupFormat, CreatedAt: time.Now().UTC(), Version: buildinfo.Version,
		Migrations: appliedMigrations(db), Options: opts, Counts: map[string]int{}, Tables: map[string][]row{}}
	for _, t := range backupTables {
		rows, err := exportTable(db, t, opts)
		if err != nil {
			return nil, fmt.Errorf("export %s: %w", t, err)
		}
		m.Tables[t] = rows
		for _, r := range rows {
			if r["deleted_at"] == nil && r["is_template"] != int64(1) {
				m.Counts[t]++ // what people see in the panel, not deleted rows
			}
		}
	}
	body, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}

	enc, err := backup.NewWriter(w, passphrase)
	if err != nil {
		return nil, err
	}
	gz := gzip.NewWriter(enc)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: backupJSON, Mode: 0o600, Size: int64(len(body)), ModTime: m.CreatedAt}); err != nil {
		return nil, err
	}
	if _, err := tw.Write(body); err != nil {
		return nil, err
	}
	if opts.Media {
		root := Media().p.MediaRoot
		seen := map[string]bool{}
		for _, a := range m.Tables["media_assets"] {
			if a["deleted_at"] != nil {
				continue // deleted: the row stays for references, the file doesn't
			}
			for _, col := range []string{"storage_path", "thumbnail_path"} {
				rel, _ := a[col].(string)
				if rel == "" || seen[rel] || strings.Contains(rel, "..") {
					continue
				}
				seen[rel] = true
				if err := addFile(tw, filepath.Join(root, rel), "media/"+filepath.ToSlash(rel)); err != nil {
					return nil, err
				}
			}
		}
	}
	for _, c := range []io.Closer{tw, gz, enc} {
		if err := c.Close(); err != nil {
			return nil, err
		}
	}
	m.Tables = nil
	return m, nil
}

func addFile(tw *tar.Writer, path, name string) error {
	f, err := os.Open(path)
	if err != nil {
		return nil // missing on disk: skip, the row still restores
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return nil
	}
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o640, Size: st.Size(), ModTime: st.ModTime()}); err != nil {
		return err
	}
	_, err = io.Copy(tw, f)
	return err
}

// ---- restore

type RestoreStatus struct {
	State     string         `json:"state"` // running, succeeded, failed
	Message   string         `json:"message"`
	Counts    map[string]int `json:"counts,omitempty"`
	SafetyDB  string         `json:"safety_copy,omitempty"`
	StartedAt time.Time      `json:"started_at"`
	EndedAt   *time.Time     `json:"ended_at,omitempty"`
}

var restoreState struct {
	mu sync.Mutex
	st *RestoreStatus
}

func RestoreState() *RestoreStatus {
	restoreState.mu.Lock()
	defer restoreState.mu.Unlock()
	if restoreState.st == nil {
		return nil
	}
	c := *restoreState.st
	return &c
}

func setRestore(st RestoreStatus) {
	restoreState.mu.Lock()
	restoreState.st = &st
	restoreState.mu.Unlock()
}

// CheckBackup opens a backup and reads its manifest (wrong passphrase,
// damaged file and incompatible version fail here, before anything changes).
func CheckBackup(path, passphrase string) (*BackupManifest, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	m, _, err := openBackup(f, passphrase)
	if m != nil {
		m.Tables = nil
	}
	return m, err
}

func openBackup(r io.Reader, passphrase string) (*BackupManifest, *tar.Reader, error) {
	dec, err := backup.NewReader(r, passphrase)
	if err != nil {
		return nil, nil, restoreErr(err)
	}
	gz, err := gzip.NewReader(dec)
	if err != nil {
		return nil, nil, restoreErr(err)
	}
	tr := tar.NewReader(gz)
	h, err := tr.Next()
	if err != nil || h.Name != backupJSON {
		return nil, nil, &ConflictError{Message: "This backup is damaged (no data found)."}
	}
	d := json.NewDecoder(tr)
	d.UseNumber()
	var m BackupManifest
	if err := d.Decode(&m); err != nil {
		return nil, nil, restoreErr(err)
	}
	if m.Format != backupFormat {
		return nil, nil, &ConflictError{Message: "This isn't a Streamly backup this version can read."}
	}
	db, err := sqlDB()
	if err != nil {
		return nil, nil, err
	}
	have := appliedMigrations(db)
	for _, mig := range m.Migrations {
		if !slices.Contains(have, mig) {
			return nil, nil, &ConflictError{Message: fmt.Sprintf("This backup comes from a newer Streamly (%s). Update this server first.", m.Version)}
		}
	}
	return &m, tr, nil
}

func restoreErr(err error) error {
	switch {
	case errors.Is(err, backup.ErrWrongPassword):
		return fieldError("passphrase", "Wrong passphrase, or the file is damaged.")
	case errors.Is(err, backup.ErrNotBackup):
		return &ConflictError{Message: "This isn't a Streamly backup file."}
	case errors.Is(err, backup.ErrTruncated):
		return &ConflictError{Message: "The backup file is incomplete; download it again."}
	}
	return &ConflictError{Message: "The backup can't be read: " + err.Error()}
}

// RestoreBackup replaces the panel's data with the backup at path. It keeps
// a copy of the current database first. Everyone is signed out.
func RestoreBackup(path, passphrase string) (*RestoreStatus, error) {
	var active int64
	_ = facades.Orm().Query().Raw(`SELECT count(*) FROM broadcast_runs WHERE status IN ('starting','live','reconnecting','stopping')`).Scan(&active)
	if active > 0 {
		return nil, &ConflictError{Message: fmt.Sprintf("%d broadcast(s) are running. Stop them before restoring.", active)}
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	m, tr, err := openBackup(f, passphrase)
	if err != nil {
		return nil, err
	}
	st := &RestoreStatus{State: "running", StartedAt: time.Now().UTC(), Counts: m.Counts}

	// 1. Media files to a staging folder (nothing changes yet).
	root := Media().p.MediaRoot
	stage := filepath.Join(root, ".restore-"+time.Now().UTC().Format("20060102-150405"))
	defer os.RemoveAll(stage)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, restoreErr(err)
		}
		rel, ok := strings.CutPrefix(h.Name, "media/")
		if !ok || h.Typeflag != tar.TypeReg {
			continue
		}
		clean := filepath.Clean("/" + rel)[1:]
		if clean == "" || strings.HasPrefix(clean, "..") {
			continue
		}
		dest := filepath.Join(stage, clean)
		if err := os.MkdirAll(filepath.Dir(dest), 0o750); err != nil {
			return nil, err
		}
		out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o640)
		if err != nil {
			return nil, err
		}
		_, cerr := io.Copy(out, tr)
		out.Close()
		if cerr != nil {
			return nil, restoreErr(cerr)
		}
	}

	// 2. A copy of the current database, in case.
	safety := filepath.Join(BackupDir(), "pre-restore-"+time.Now().UTC().Format("20060102-150405")+".db")
	if abs, err := filepath.Abs(safety); err == nil {
		_ = os.MkdirAll(filepath.Dir(abs), 0o750)
		if _, err := facades.Orm().Query().Exec(`VACUUM INTO ?`, sqlitedb.BackupURI(abs, facades.Config().GetString("DB_KEY", ""))); err != nil {
			return nil, fmt.Errorf("keep a copy of the current database: %w", err)
		}
		_ = os.Chmod(abs, 0o600)
		st.SafetyDB = abs
	}

	// 3. Replace the data in one transaction.
	db, err := sqlDB()
	if err != nil {
		return nil, err
	}
	var oldIPTV []string
	_ = facades.Orm().Query().Raw(`SELECT id FROM iptv_playlists`).Pluck("id", &oldIPTV)
	if err := replaceData(db, m); err != nil {
		return nil, fmt.Errorf("restore failed, nothing was changed: %w", err)
	}

	// 4. After the commit: media files, caches, playlist downloads.
	_ = filepath.Walk(stage, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(stage, p)
		dest := filepath.Join(root, rel)
		_ = os.MkdirAll(filepath.Dir(dest), 0o750)
		_ = moveFile(p, dest)
		return nil
	})
	for _, id := range oldIPTV {
		removeDB(Playlists().file(id))
	}
	resetCachesAfterRestore()
	for _, r := range m.Tables["iptv_playlists"] {
		if id, _ := r["id"].(string); id != "" {
			go Playlists().start(id)
		}
	}
	now := time.Now().UTC()
	st.State, st.Message, st.EndedAt = "succeeded", "Restored. Sign in again with an account from the backup.", &now
	setRestore(*st)
	return st, nil
}

// wipeTables empties what a restore replaces, children first.
var wipeTables = []string{
	"sessions", "telegram_links", "notification_rules", "notification_deliveries", "notification_channels",
	"broadcast_schedules", "broadcast_destinations", "broadcast_sources", "broadcasts",
	"sources", "destinations", "playlist_items", "playlists", "overlay_elements", "overlay_templates",
	"media_assets", "media_folders", "iptv_playlists", "api_tokens", "user_roles", "notification_reads", "notifications",
	"users", "plans", "encoding_profiles", "system_settings",
}

func tableColumns(tx *sql.Tx, table string) (map[string]bool, error) {
	rs, err := tx.Query(`SELECT name FROM pragma_table_info(?)`, table)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	cols := map[string]bool{}
	for rs.Next() {
		var n string
		if rs.Scan(&n) == nil {
			cols[n] = true
		}
	}
	return cols, rs.Err()
}

func jsonValue(v any) any {
	switch n := v.(type) {
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return i
		}
		f, _ := n.Float64()
		return f
	case map[string]any, []any:
		b, _ := json.Marshal(n)
		return string(b)
	}
	return v
}

func replaceData(db *sql.DB, m *BackupManifest) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // a no-op after Commit
	if _, err := tx.Exec(`PRAGMA defer_foreign_keys = ON`); err != nil {
		return err
	}
	for _, t := range wipeTables {
		if _, err := tx.Exec(`DELETE FROM ` + t); err != nil && !strings.Contains(err.Error(), "no such table") {
			return fmt.Errorf("clear %s: %w", t, err)
		}
	}
	for _, t := range backupTables {
		rows := m.Tables[t]
		if len(rows) == 0 {
			continue
		}
		if t == "user_roles" {
			for _, r := range rows {
				if _, err := tx.Exec(`INSERT OR IGNORE INTO user_roles (user_id, role_id) SELECT ?, id FROM roles WHERE name = ?`,
					jsonValue(r["user_id"]), jsonValue(r["role"])); err != nil {
					return fmt.Errorf("user_roles: %w", err)
				}
			}
			continue
		}
		cols, err := tableColumns(tx, t)
		if err != nil {
			return err
		}
		for _, r := range rows {
			if t == "system_settings" {
				if err := resealSetting(r); err != nil {
					return err
				}
			}
			if sc, ok := sealedColumns[t]; ok {
				if plain, _ := r[plainKey].(string); plain != "" {
					ct, v, err := Seal(plain)
					if err != nil {
						return err
					}
					r[sc[0]], r[sc[1]] = ct, int64(v)
				}
				delete(r, plainKey)
			}
			switch t {
			case "broadcasts":
				r["server_id"] = nil // remote servers aren't part of a backup
				if s, _ := r["status"].(string); s != "draft" && s != "scheduled" {
					r["status"] = "stopped"
				}
			case "iptv_playlists":
				r["status"] = "pending"
			}
			names := make([]string, 0, len(r))
			args := make([]any, 0, len(r))
			for c, v := range r {
				if cols[c] {
					names = append(names, c)
					args = append(args, jsonValue(v))
				}
			}
			q := `INSERT INTO ` + t + ` ("` + strings.Join(names, `", "`) + `") VALUES (` + strings.TrimSuffix(strings.Repeat("?, ", len(names)), ", ") + `)`
			if _, err := tx.Exec(q, args...); err != nil {
				return fmt.Errorf("%s %v: %w", t, r["id"], err)
			}
		}
	}
	// Say which reference is broken instead of a bare constraint error.
	if bad, err := queryTxRows(tx, `PRAGMA foreign_key_check`); err == nil && len(bad) > 0 {
		return fmt.Errorf("the backup refers to missing rows (%v in %v -> %v)", bad[0]["rowid"], bad[0]["table"], bad[0]["parent"])
	}
	return tx.Commit()
}

func queryTxRows(tx *sql.Tx, q string) ([]row, error) {
	rs, err := tx.Query(q)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	cols, _ := rs.Columns()
	var out []row
	for rs.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if rs.Scan(ptrs...) == nil {
			r := row{}
			for i, c := range cols {
				r[c] = vals[i]
			}
			out = append(out, r)
		}
	}
	return out, rs.Err()
}

// resetCachesAfterRestore forgets everything cached about users, accounts
// and settings, and reloads the mail and bot settings.
func resetCachesAfterRestore() {
	_ = facades.Cache().Flush()
	tenantCache.Range(func(k, _ any) bool { tenantCache.Delete(k); return true })
	ownerCache.Range(func(k, _ any) bool { ownerCache.Delete(k); return true })
	bot.mu.Lock()
	bot.loaded, bot.token, bot.username = false, "", ""
	bot.gen++
	bot.mu.Unlock()
	ApplyMailSettings()
}

func MarkRestoreRunning() {
	if st := RestoreState(); st != nil && st.State == "running" {
		return
	}
	setRestore(RestoreStatus{State: "running", Message: "Restoring…", StartedAt: time.Now().UTC()})
}

func SetRestoreFailed(err error, at time.Time) {
	msg := err.Error()
	var ce *ConflictError
	if errors.As(err, &ce) {
		msg = ce.Message
	}
	var ve *ValidationError
	if errors.As(err, &ve) {
		for _, m := range ve.Fields {
			if len(m) > 0 {
				msg = m[0]
			}
		}
	}
	st := RestoreStatus{State: "failed", Message: msg, EndedAt: &at}
	if cur := RestoreState(); cur != nil {
		st.StartedAt = cur.StartedAt
	}
	setRestore(st)
}

// BackupDir is where safety copies and uploaded backups go: "backups" next
// to the database file (on servers, /var/lib/streamly/backups, with the
// upgrade backups).
func BackupDir() string {
	db, _ := facades.Config().Env("DB_DATABASE", "storage/streamly.db").(string)
	abs, err := filepath.Abs(filepath.Join(filepath.Dir(db), "backups"))
	if err != nil {
		return filepath.Join("storage", "backups")
	}
	return abs
}
