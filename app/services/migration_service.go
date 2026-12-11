package services

import (
	"compress/gzip"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/goravel/framework/support/carbon"

	"streamly/app/authz"
	"streamly/app/facades"
	"streamly/app/models"
	"streamly/internal/backup"
	"streamly/internal/buildinfo"
)

// Moving to another server. The old server makes a migration key (Settings
// → Backup); the new one is given the old one's address and the key, and
// copies everything across by itself: the data and media as a full backup,
// then every IPTV playlist, however big, straight into its own storage.
//
// The key never crosses the network. Each request is signed with it
// (HMAC-SHA256 over the method, path, time and a random nonce) and every
// answer is encrypted with a key derived from it and that request's nonce
// (scrypt + AES-256-GCM, the backup format), so the copy is private and
// can't be tampered with even over plain HTTP. Keys last 24 hours.

const (
	MigrationKeyPrefix = "smig_"
	migrationAbility   = "migration"
	migrationKeyTTL    = 24 * time.Hour
	migrationClockSkew = 5 * time.Minute
	migrationIdle      = 3 * time.Minute // no bytes for this long: give up
	MigrationPath      = "/api/migration/v1"
)

// ---- the old server: keys and requests

type MigrationKey struct {
	Key       string    `json:"key"`
	ExpiresAt time.Time `json:"expires_at"`
}

// CreateMigrationKey makes a key another server uses to copy this one.
func CreateMigrationKey(userID string) (*MigrationKey, error) {
	raw, err := randomToken()
	if err != nil {
		return nil, err
	}
	id := models.NewID()
	key := MigrationKeyPrefix + id + "." + strings.TrimPrefix(raw, TokenPrefix)
	exp := time.Now().UTC().Add(migrationKeyTTL)
	ab, _ := json.Marshal([]string{migrationAbility})
	if _, err := facades.Orm().Query().Exec(`INSERT INTO api_tokens (id, user_id, name, prefix, token_hash, abilities, expires_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		id, userID, "Migration key", MigrationKeyPrefix+id[len(id)-4:], hashToken(key), string(ab),
		carbon.NewDateTime(carbon.FromStdTime(exp))); err != nil {
		return nil, err
	}
	return &MigrationKey{Key: key, ExpiresAt: exp}, nil
}

func parseMigrationKey(key string) (id string, secret []byte, err error) {
	key = strings.TrimSpace(key)
	rest, ok := strings.CutPrefix(key, MigrationKeyPrefix)
	id, _, ok2 := strings.Cut(rest, ".")
	if !ok || !ok2 || len(id) != 36 {
		return "", nil, fieldError("key", "This isn't a migration key. Make one on the old server: Settings → Backup → Let another server copy this one.")
	}
	return id, []byte(hashToken(key)), nil
}

func migrationMAC(secret []byte, parts ...string) string {
	m := hmac.New(sha256.New, secret)
	m.Write([]byte(strings.Join(parts, "\n")))
	return hex.EncodeToString(m.Sum(nil))
}

func signMigration(id string, secret []byte, method, uri, ts, nonce string) string {
	return fmt.Sprintf("Streamly-Migration id=%s, ts=%s, nonce=%s, sig=%s", id, ts, nonce, migrationMAC(secret, method, uri, ts, nonce))
}

// SignMigrationRequest is the Authorization header for a request made
// with key (and the passphrase its answer is encrypted with).
func SignMigrationRequest(key, method, uri string, at time.Time, nonce string) (header, pass string, err error) {
	id, secret, err := parseMigrationKey(key)
	if err != nil {
		return "", "", err
	}
	return signMigration(id, secret, method, uri, strconv.FormatInt(at.Unix(), 10), nonce), migrationPass(secret, nonce), nil
}

// migrationPass is the passphrase an answer is encrypted with.
func migrationPass(secret []byte, nonce string) string { return migrationMAC(secret, "enc", nonce) }

var errMigrationAuth = errors.New("migration: not authorised")

// VerifyMigrationRequest checks a signed request and returns the
// passphrase to encrypt the answer with.
func VerifyMigrationRequest(header, method, requestURI string) (string, error) {
	scheme, params, ok := strings.Cut(header, " ")
	if !ok || scheme != "Streamly-Migration" {
		return "", errMigrationAuth
	}
	p := map[string]string{}
	for _, kv := range strings.Split(params, ",") {
		k, v, _ := strings.Cut(strings.TrimSpace(kv), "=")
		p[k] = v
	}
	ts, err := strconv.ParseInt(p["ts"], 10, 64)
	if err != nil || len(p["nonce"]) < 32 || len(p["nonce"]) > 64 || len(p["sig"]) != 64 || len(p["id"]) != 36 {
		return "", errMigrationAuth
	}
	if d := time.Since(time.Unix(ts, 0)); d > migrationClockSkew || d < -migrationClockSkew {
		return "", fmt.Errorf("%w: the clocks of the two servers differ by %s; set the time on both", errMigrationAuth, d.Round(time.Second))
	}
	var rows []struct {
		UserID    string
		TokenHash string
		Abilities string
	}
	if err := facades.Orm().Query().Raw(`SELECT user_id, token_hash, abilities FROM api_tokens WHERE id = ? AND revoked_at IS NULL AND expires_at > ?`,
		p["id"], carbon.NewDateTime(carbon.Now())).Scan(&rows); err != nil || len(rows) == 0 {
		return "", errMigrationAuth
	}
	var ab []string
	if json.Unmarshal([]byte(rows[0].Abilities), &ab) != nil || !slices.Equal(ab, []string{migrationAbility}) {
		return "", errMigrationAuth
	}
	secret := []byte(rows[0].TokenHash)
	if !hmac.Equal([]byte(migrationMAC(secret, method, requestURI, p["ts"], p["nonce"])), []byte(p["sig"])) {
		return "", errMigrationAuth
	}
	// The key's owner must still be able to run the server.
	var user models.User
	if facades.Orm().Query().Where("id", rows[0].UserID).First(&user) != nil || user.ID == "" || user.IsDisabled() {
		return "", errMigrationAuth
	}
	perms, err := NewAuthzService().Permissions(user.ID)
	if err != nil || !(slices.Contains(perms, authz.Wildcard) || slices.Contains(perms, "system.update")) {
		return "", errMigrationAuth
	}
	// Each nonce once.
	if !facades.Cache().Add("mig-nonce:"+p["nonce"], true, 2*migrationClockSkew) {
		return "", errMigrationAuth
	}
	_, _ = facades.Orm().Query().Exec(`UPDATE api_tokens SET last_used_at = ? WHERE id = ?`, carbon.NewDateTime(carbon.Now()), p["id"])
	return migrationPass(secret, p["nonce"]), nil
}

// MigrationSummary is what the old server has.
type MigrationSummary struct {
	Version    string              `json:"version"`
	Name       string              `json:"name"`
	Counts     map[string]int64    `json:"counts"`
	MediaBytes int64               `json:"media_bytes"`
	Playlists  []MigrationPlaylist `json:"playlists"`
}

type MigrationPlaylist struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Origin   string `json:"origin"`
	Status   string `json:"status"`
	Channels int64  `json:"channels"`
	Bytes    int64  `json:"bytes"`
}

func MigrationHello() (*MigrationSummary, error) {
	s := &MigrationSummary{Version: buildinfo.Version, Counts: map[string]int64{}}
	s.Name, _ = os.Hostname()
	for table, q := range map[string]string{
		"users":        `SELECT count(*) FROM users WHERE deleted_at IS NULL`,
		"sources":      `SELECT count(*) FROM sources WHERE deleted_at IS NULL`,
		"destinations": `SELECT count(*) FROM destinations WHERE deleted_at IS NULL`,
		"broadcasts":   `SELECT count(*) FROM broadcasts WHERE deleted_at IS NULL`,
		"media":        `SELECT count(*) FROM media_assets WHERE deleted_at IS NULL`,
	} {
		var n int64
		_ = facades.Orm().Query().Raw(q).Scan(&n)
		s.Counts[table] = n
	}
	_ = facades.Orm().Query().Raw(`SELECT coalesce(sum(size_bytes), 0) FROM media_assets WHERE deleted_at IS NULL`).Scan(&s.MediaBytes)
	var pls []models.IPTVPlaylist
	if err := facades.Orm().Query().Order("created_at").Find(&pls); err != nil {
		return nil, err
	}
	for _, p := range pls {
		s.Playlists = append(s.Playlists, MigrationPlaylist{ID: p.ID, Name: p.Name, Origin: p.Origin, Status: p.Status, Channels: p.ChannelCount, Bytes: p.Bytes})
	}
	return s, nil
}

// MigrationExport writes the full backup a migration restores.
func MigrationExport(w io.Writer, pass string, media bool) error {
	_, err := ExportBackup(w, pass, BackupOptions{Media: media, IPTV: true, allIPTV: true})
	return err
}

// MigrationPlaylistM3U writes one playlist as encrypted, compressed M3U.
func MigrationPlaylistM3U(ctx context.Context, id, pass string, w io.Writer) error {
	enc, err := backup.NewWriter(w, pass)
	if err != nil {
		return err
	}
	gz, _ := gzip.NewWriterLevel(enc, gzip.BestSpeed)
	if _, err := Playlists().WriteM3U(ctx, id, gz); err != nil {
		return err // the answer stays incomplete: the new server sees that
	}
	if err := gz.Close(); err != nil {
		return err
	}
	return enc.Close()
}

// MigrationSealJSON encrypts a small answer.
func MigrationSealJSON(w io.Writer, pass string, v any) error {
	enc, err := backup.NewWriter(w, pass)
	if err != nil {
		return err
	}
	if err := json.NewEncoder(enc).Encode(v); err != nil {
		return err
	}
	return enc.Close()
}

// ---- the new server: connecting and copying

type migrationClient struct {
	base   *url.URL
	id     string
	secret []byte
	http   *http.Client
}

func newMigrationClient(address, key string) (*migrationClient, error) {
	id, secret, err := parseMigrationKey(key)
	if err != nil {
		return nil, err
	}
	address = strings.TrimRight(strings.TrimSpace(address), "/")
	if address == "" {
		return nil, fieldError("address", "Enter the old server's address, such as 203.0.113.10:3000 or https://panel.example.com.")
	}
	if !strings.Contains(address, "://") {
		address = "http://" + address
	}
	u, err := url.Parse(address)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return nil, fieldError("address", "Enter the old server's address, such as 203.0.113.10:3000 or https://panel.example.com.")
	}
	u.Path, u.RawQuery, u.Fragment = strings.TrimRight(u.Path, "/"), "", ""
	tr := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 2 * time.Minute, // the backup is prepared before it starts
		DisableCompression:    true,
	}
	return &migrationClient{base: u, id: id, secret: secret, http: &http.Client{Transport: tr}}, nil
}

// get makes a signed request and returns the body decrypted.
func (c *migrationClient) get(ctx context.Context, path string) (io.ReadCloser, string, error) {
	nonce := make([]byte, 24)
	if _, err := rand.Read(nonce); err != nil {
		return nil, "", err
	}
	n := hex.EncodeToString(nonce)
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	ref, _ := url.Parse(path)
	full := c.base.ResolveReference(&url.URL{Path: c.base.Path + ref.Path, RawQuery: ref.RawQuery})
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, full.String(), nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Authorization", signMigration(c.id, c.secret, http.MethodGet, full.RequestURI(), ts, n))
	req.Header.Set("User-Agent", "Streamly/"+buildinfo.Version+" (migration)")
	res, err := c.http.Do(req)
	if err != nil {
		return nil, "", &ConflictError{Message: "Can't reach the old server: " + userMessage(err)}
	}
	if res.StatusCode != http.StatusOK {
		defer res.Body.Close()
		var e struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&e)
		switch {
		case res.StatusCode == http.StatusNotFound && e.Error.Message == "":
			return nil, "", &ConflictError{Message: "The old server doesn't support moving yet (update it to the same Streamly version), or the address is wrong."}
		case e.Error.Message != "":
			return nil, "", &ConflictError{Message: "The old server says: " + e.Error.Message}
		}
		return nil, "", &ConflictError{Message: fmt.Sprintf("The old server answered %s.", res.Status)}
	}
	return res.Body, migrationPass(c.secret, n), nil
}

func (c *migrationClient) hello(ctx context.Context) (*MigrationSummary, error) {
	body, pass, err := c.get(ctx, MigrationPath+"/hello")
	if err != nil {
		return nil, err
	}
	defer body.Close()
	dec, err := backup.NewReader(io.LimitReader(body, 32<<20), pass)
	if err != nil {
		return nil, &ConflictError{Message: "The old server's answer can't be decrypted. Check the key."}
	}
	var s MigrationSummary
	if err := json.NewDecoder(dec).Decode(&s); err != nil {
		return nil, &ConflictError{Message: "The old server's answer is damaged: " + err.Error()}
	}
	return &s, nil
}

// MigrationConnect checks the address and key and says what would move.
func MigrationConnect(ctx context.Context, address, key string) (*MigrationSummary, error) {
	c, err := newMigrationClient(address, key)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return c.hello(ctx)
}

// MigrationStatus is the progress of a move, on the new server.
type MigrationStatus struct {
	State      string                    `json:"state"` // running, succeeded, failed
	Step       string                    `json:"step"`  // connecting, copying, restoring, playlists, done
	Message    string                    `json:"message"`
	From       string                    `json:"from"`
	Bytes      int64                     `json:"bytes"` // backup bytes received
	Summary    *MigrationSummary         `json:"summary,omitempty"`
	Playlists  []MigrationPlaylistStatus `json:"playlists,omitempty"`
	StartedAt  time.Time                 `json:"started_at"`
	EndedAt    *time.Time                `json:"ended_at,omitempty"`
	SafetyCopy string                    `json:"safety_copy,omitempty"`
}

type MigrationPlaylistStatus struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Status   string `json:"status"`
	Channels int64  `json:"channels"`
	Expected int64  `json:"expected"`
	Error    string `json:"error,omitempty"`
}

var migration struct {
	mu    sync.Mutex
	st    *MigrationStatus
	bytes atomic.Int64
}

func setMigration(f func(st *MigrationStatus)) {
	migration.mu.Lock()
	defer migration.mu.Unlock()
	f(migration.st)
}

// MigrationState is the last move's progress (nil: none since start).
func MigrationState() *MigrationStatus {
	migration.mu.Lock()
	if migration.st == nil {
		migration.mu.Unlock()
		return nil
	}
	st := *migration.st
	migration.mu.Unlock()
	st.Bytes = migration.bytes.Load()
	if st.Summary != nil && (st.Step == "playlists" || st.Step == "done") {
		st.Playlists = nil
		pending := 0
		for _, p := range st.Summary.Playlists {
			ps := MigrationPlaylistStatus{ID: p.ID, Name: p.Name, Expected: p.Channels, Status: "missing"}
			if pl, err := Playlists().Find(p.ID); err == nil {
				ps.Status, ps.Channels, ps.Error = pl.Status, pl.ChannelCount, deref(pl.Error)
			}
			if ps.Status == "pending" || ps.Status == "downloading" {
				pending++
			}
			st.Playlists = append(st.Playlists, ps)
		}
		if st.Step == "playlists" && pending == 0 {
			setMigration(func(m *MigrationStatus) { m.Step = "done"; m.Message = "Everything has been copied." })
			st.Step, st.Message = "done", "Everything has been copied."
		}
	}
	return &st
}

// StartMigration copies everything from the old server, in the background.
// What's on this server now is replaced (a copy of it is kept).
func StartMigration(address, key string, media bool) (*MigrationStatus, error) {
	c, err := newMigrationClient(address, key)
	if err != nil {
		return nil, err
	}
	if st := MigrationState(); st != nil && st.State == "running" && st.Step != "playlists" {
		return nil, &ConflictError{Message: "A move is already running."}
	}
	if st := RestoreState(); st != nil && st.State == "running" {
		return nil, &ConflictError{Message: "A restore is running."}
	}
	var active int64
	_ = facades.Orm().Query().Raw(`SELECT count(*) FROM broadcast_runs WHERE status IN ('starting','live','reconnecting','stopping')`).Scan(&active)
	if active > 0 {
		return nil, &ConflictError{Message: fmt.Sprintf("%d broadcast(s) are running on this server. Stop them first.", active)}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	sum, err := c.hello(ctx)
	cancel()
	if err != nil {
		return nil, err
	}
	migration.mu.Lock()
	migration.st = &MigrationStatus{State: "running", Step: "copying", Message: "Copying the data and media…", From: c.base.Host, Summary: sum, StartedAt: time.Now().UTC()}
	migration.bytes.Store(0)
	migration.mu.Unlock()
	go runMigration(c, sum, media)
	return MigrationState(), nil
}

func runMigration(c *migrationClient, sum *MigrationSummary, media bool) {
	fail := func(err error) {
		facades.Log().Error("migration: " + err.Error())
		now := time.Now().UTC()
		setMigration(func(m *MigrationStatus) { m.State, m.Message, m.EndedAt = "failed", userMessage(err), &now })
	}
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)

	// 1. The backup, to a file (it is encrypted as it arrives).
	path := filepath.Join(BackupDir(), "migration-"+time.Now().UTC().Format("20060102-150405")+".stbk")
	_ = os.MkdirAll(filepath.Dir(path), 0o750)
	defer os.Remove(path)
	q := "?media=0"
	if media {
		q = "?media=1"
	}
	body, pass, err := c.get(ctx, MigrationPath+"/backup"+q)
	if err != nil {
		fail(err)
		return
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		body.Close()
		fail(err)
		return
	}
	idle := time.AfterFunc(migrationIdle, func() { cancel(errors.New("the old server stopped sending data")) })
	_, err = io.Copy(f, &idleReader{r: body, idle: idle, n: &migration.bytes})
	idle.Stop()
	body.Close()
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		if cause := context.Cause(ctx); cause != nil {
			err = cause
		}
		fail(fmt.Errorf("copying the data stopped: %w", err))
		return
	}

	// 2. Playlists read from the old server once restored.
	for _, p := range sum.Playlists {
		if p.Status != "ready" {
			continue // a link downloads from its provider; nothing to copy
		}
		id := p.ID
		Playlists().SetOpener(id, func(ctx context.Context) (io.ReadCloser, error) {
			return c.playlist(ctx, id)
		})
	}

	// 3. Replace this server's data.
	setMigration(func(m *MigrationStatus) { m.Step, m.Message = "restoring", "Restoring on this server…" })
	MarkRestoreRunning()
	st, err := RestoreBackup(path, pass)
	if err != nil {
		SetRestoreFailed(err, time.Now().UTC())
		for _, p := range sum.Playlists {
			Playlists().SetOpener(p.ID, nil)
		}
		fail(err)
		return
	}
	NewAuditService().Record(nil, AuditEntry{ActorType: "system", Action: "migration.restored", SubjectType: "backup",
		Changes: map[string]any{"from": c.base.Host, "counts": st.Counts, "safety_copy": st.SafetyDB}})
	now := time.Now().UTC()
	setMigration(func(m *MigrationStatus) {
		m.State, m.Step, m.EndedAt, m.SafetyCopy = "succeeded", "playlists", &now, st.SafetyDB
		m.Message = "Data restored. IPTV playlists keep copying in the background. Sign in with an account from the old server."
	})
}

// playlist opens one playlist's M3U from the old server.
func (c *migrationClient) playlist(ctx context.Context, id string) (io.ReadCloser, error) {
	body, pass, err := c.get(ctx, MigrationPath+"/playlists/"+url.PathEscape(id))
	if err != nil {
		return nil, err
	}
	dec, err := backup.NewReader(body, pass)
	if err != nil {
		body.Close()
		return nil, errors.New("The old server's playlist can't be decrypted.")
	}
	gz, err := gzip.NewReader(dec)
	if err != nil {
		body.Close()
		return nil, errors.New("The old server's playlist is damaged.")
	}
	return struct {
		io.Reader
		io.Closer
	}{gz, body}, nil
}

type idleReader struct {
	r    io.Reader
	idle *time.Timer
	n    *atomic.Int64
}

func (r *idleReader) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	if n > 0 {
		r.idle.Reset(migrationIdle)
		r.n.Add(int64(n))
	}
	return n, err
}
