package services

import (
	"bufio"
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/goravel/framework/support/path"
	_ "github.com/ncruces/go-sqlite3/driver"
	"github.com/spf13/cast"

	"streamly/app/facades"
	"streamly/app/models"
	"streamly/app/platform"
	"streamly/internal/ffmpeg"
	"streamly/internal/m3u"
	"streamly/internal/security"
	"streamly/internal/sqlitedb"
)

// Saved IPTV playlists. A provider's list can run to hundreds of megabytes
// and millions of entries (live channels plus films and series), far too big
// to send to a browser. The server streams the download straight into one
// encrypted SQLite file per playlist (storage/iptv/<id>.db) and the
// panel browses it by group, page by page, like an API.

const (
	playlistBatch         = 20000            // rows per transaction
	playlistRowsPerInsert = 100              // rows per INSERT statement (9 values each, under SQLite's 32766)
	playlistHeaderWait    = 60 * time.Second // provider panels can be slow to start answering
	playlistIdleTimeout   = 2 * time.Minute  // no bytes for this long: give up
	playlistMaxDuration   = 2 * time.Hour
	playlistMaxGroups     = 200000
	playlistMaxPerPage    = 500
	playlistParallelJobs  = 2
)

// PlaylistInput creates a playlist from a URL, a chunked upload, or text.
type PlaylistInput struct {
	Name      string `json:"name"`
	URL       string `json:"url"`
	UserAgent string `json:"user_agent"`
	UploadID  string `json:"upload_id"`
	Content   string `json:"content"`
}

// PlaylistGroup is a group-title and how many channels it has.
type PlaylistGroup struct {
	Name  string `json:"name"`
	Count int64  `json:"count"`
}

// PlaylistChannel is one row as the panel sees it. The full URL stays on
// the server (IPTV links carry the account's username and password).
type PlaylistChannel struct {
	Index      int64  `json:"index"`
	Name       string `json:"name"`
	Group      string `json:"group"`
	Logo       string `json:"logo"`
	TvgID      string `json:"tvg_id"`
	Kind       string `json:"kind"` // live | movie | series
	DisplayURL string `json:"display_url"`
}

// ChannelQuery pages through a playlist.
type ChannelQuery struct {
	Group   string
	Search  string
	Kind    string
	Page    int
	PerPage int
}

type PlaylistService struct {
	p    *platform.Platform
	root string
	sem  chan struct{}

	mu   sync.Mutex
	jobs map[string]context.CancelFunc
	// openers read a playlist from somewhere other than its origin: a
	// migration copies each one from the old server (see migration_service).
	openers map[string]PlaylistOpener
}

// PlaylistOpener opens a playlist's M3U text.
type PlaylistOpener func(ctx context.Context) (io.ReadCloser, error)

// SetOpener makes the next downloads of playlist id read from open (until
// one succeeds); nil removes it.
func (s *PlaylistService) SetOpener(id string, open PlaylistOpener) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.openers == nil {
		s.openers = map[string]PlaylistOpener{}
	}
	if open == nil {
		delete(s.openers, id)
	} else {
		s.openers[id] = open
	}
}

func (s *PlaylistService) opener(id string) PlaylistOpener {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.openers[id]
}

var (
	playlistOnce sync.Once
	playlistSvc  *PlaylistService
)

func Playlists() *PlaylistService {
	playlistOnce.Do(func() {
		playlistSvc = &PlaylistService{p: platform.Get(), root: path.Storage("iptv"),
			sem: make(chan struct{}, playlistParallelJobs), jobs: map[string]context.CancelFunc{}}
		// A download cut short by a restart cannot resume: say so.
		_, _ = facades.Orm().Query().Exec(`UPDATE iptv_playlists SET status = 'failed', error = 'Interrupted when Streamly restarted. Refresh to download it again.', updated_at = now()
			WHERE status IN ('pending', 'downloading')`)
	})
	return playlistSvc
}

func (s *PlaylistService) maxBytes() int64 {
	return cast.ToInt64(facades.Config().Env("STREAMLY_PLAYLIST_MAX_MB", 2048)) << 20
}

func (s *PlaylistService) file(id string) string { return filepath.Join(s.root, id+".db") }

func (s *PlaylistService) key() string { return facades.Config().GetString("DB_KEY", "") }

func (s *PlaylistService) List(acc Account) ([]models.IPTVPlaylist, error) {
	var list []models.IPTVPlaylist
	err := acc.Scope(facades.Orm().Query(), "owner_id").Order("created_at desc").Find(&list)
	return list, err
}

func (s *PlaylistService) Find(id string) (*models.IPTVPlaylist, error) {
	var pl models.IPTVPlaylist
	if err := facades.Orm().Query().Where("id", id).First(&pl); err != nil || pl.ID == "" {
		return nil, ErrNotFound
	}
	return &pl, nil
}

// PlaylistResource is the API shape of a playlist.
func PlaylistResource(pl *models.IPTVPlaylist) map[string]any {
	out := map[string]any{
		"id": pl.ID, "name": pl.Name, "origin": pl.Origin, "user_agent": pl.UserAgent, "status": pl.Status, "error": pl.Error,
		"bytes": pl.Bytes, "total_bytes": pl.TotalBytes, "channel_count": pl.ChannelCount, "group_count": pl.GroupCount,
		"refreshed_at": pl.RefreshedAt, "created_at": pl.CreatedAt, "updated_at": pl.UpdatedAt, "url": "",
	}
	if u, err := url.Parse(pl.URL); err == nil && pl.URL != "" {
		out["url"] = DisplayURL(u)
	}
	return out
}

// Create saves a playlist and starts reading it in the background.
func (s *PlaylistService) Create(ctx context.Context, in PlaylistInput, userID string) (*models.IPTVPlaylist, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.URL = strings.TrimSpace(in.URL)
	if len(in.Name) > 120 {
		return nil, fieldError("name", "Keep the name under 120 characters.")
	}
	if err := validHeader(in.UserAgent, 512); err != nil {
		return nil, fieldError("user_agent", "The User-Agent "+err.Error())
	}
	pl := &models.IPTVPlaylist{Model: models.Model{ID: models.NewID()}, UserAgent: strings.TrimSpace(in.UserAgent), Status: "pending", CreatedBy: &userID, OwnerID: OwnerFor(userID)}
	switch {
	case in.URL != "":
		u, err := s.checkURL(ctx, in.URL)
		if err != nil {
			return nil, err
		}
		pl.Origin, pl.URL = "url", u.String()
		pl.Name = cmp.Or(in.Name, defaultPlaylistName(u))
	case in.UploadID != "":
		name, err := Media().TakeUpload(in.UploadID, userID, s.file(pl.ID)+".src")
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				return nil, fieldError("upload_id", "The upload was not found. Upload the file again.")
			}
			return nil, err
		}
		pl.Origin = "upload"
		pl.Name = cmp.Or(in.Name, strings.TrimSuffix(name, filepath.Ext(name)), "Playlist")
	case strings.TrimSpace(in.Content) != "":
		if len(in.Content) > m3uMaxContent {
			return nil, fieldError("content", "Pasted playlists can be up to 3 MB. Upload the file or use its URL instead.")
		}
		if err := os.MkdirAll(s.root, 0o750); err != nil {
			return nil, err
		}
		if err := os.WriteFile(s.file(pl.ID)+".src", []byte(in.Content), 0o640); err != nil {
			return nil, err
		}
		pl.Origin = "paste"
		pl.Name = cmp.Or(in.Name, "Pasted playlist")
	default:
		return nil, fieldError("url", "Enter the playlist URL, or upload or paste the playlist.")
	}
	pl.Name = truncate(pl.Name, 120)
	if err := facades.Orm().Query().Create(pl); err != nil {
		_ = os.Remove(s.file(pl.ID) + ".src")
		return nil, err
	}
	s.start(pl.ID)
	return s.Find(pl.ID)
}

func (s *PlaylistService) checkURL(ctx context.Context, raw string) (*url.URL, error) {
	u, err := s.p.Policy.CheckURL(ctx, raw, "http", "https")
	if err != nil {
		if errors.Is(err, security.ErrBlockedAddress) {
			return nil, fieldError("url", "This address points to a private or local network, which isn't allowed.")
		}
		return nil, fieldError("url", capitalize(err.Error())+".")
	}
	return u, nil
}

func defaultPlaylistName(u *url.URL) string {
	if base := strings.TrimSuffix(filepath.Base(u.Path), filepath.Ext(u.Path)); base != "" && base != "." && base != "/" && base != "get" {
		return u.Hostname() + " · " + base
	}
	return u.Hostname()
}

// Refresh downloads a URL playlist again. The old channels stay browsable
// until the new copy is complete.
func (s *PlaylistService) Refresh(id string) (*models.IPTVPlaylist, error) {
	pl, err := s.Find(id)
	if err != nil {
		return nil, err
	}
	if pl.Origin != "url" && s.opener(id) == nil {
		return nil, &ConflictError{Message: "Only playlists added by URL can be refreshed. Upload the file again instead."}
	}
	s.mu.Lock()
	_, running := s.jobs[id]
	s.mu.Unlock()
	if running {
		return nil, &ConflictError{Message: "This playlist is already downloading."}
	}
	if _, err := facades.Orm().Query().Exec(`UPDATE iptv_playlists SET status = 'pending', error = NULL, bytes = 0, total_bytes = 0, updated_at = now() WHERE id = ?`, id); err != nil {
		return nil, err
	}
	s.start(id)
	return s.Find(id)
}

// Delete stops a running download and removes the playlist and its file.
func (s *PlaylistService) Delete(id string) error {
	if _, err := s.Find(id); err != nil {
		return err
	}
	s.mu.Lock()
	if cancel, ok := s.jobs[id]; ok {
		cancel()
	}
	s.mu.Unlock()
	if _, err := facades.Orm().Query().Exec(`DELETE FROM iptv_playlists WHERE id = ?`, id); err != nil {
		return err
	}
	// The job removes its own temporary files when it sees the cancel.
	for _, suffix := range []string{"", "-wal", "-shm", ".src"} {
		_ = os.Remove(s.file(id) + suffix)
	}
	return nil
}

func (s *PlaylistService) start(id string) {
	ctx, cancel := context.WithTimeout(context.Background(), playlistMaxDuration)
	s.mu.Lock()
	s.jobs[id] = cancel
	s.mu.Unlock()
	go func() {
		defer func() {
			cancel()
			s.mu.Lock()
			delete(s.jobs, id)
			s.mu.Unlock()
		}()
		select {
		case s.sem <- struct{}{}:
			defer func() { <-s.sem }()
		case <-ctx.Done():
			return
		}
		if err := s.build(ctx, id); err != nil {
			if errors.Is(err, context.Canceled) {
				return // deleted
			}
			msg := userMessage(err)
			if errors.Is(err, context.DeadlineExceeded) {
				msg = "The download took longer than 2 hours."
			}
			s.p.Logger.Warn("playlist read failed", "playlist_id", id, "error", err)
			_, _ = facades.Orm().Query().Exec(`UPDATE iptv_playlists SET status = 'failed', error = ?, updated_at = now() WHERE id = ?`, msg, id)
			s.publish(id)
		}
	}()
}

func (s *PlaylistService) publish(id string) {
	if pl, err := s.Find(id); err == nil {
		PublishOwned("sources", pl.OwnerID, "playlist.updated", PlaylistResource(pl), true)
	}
}

// build reads the playlist into <id>.db.tmp and swaps it in when complete.
func (s *PlaylistService) build(ctx context.Context, id string) error {
	pl, err := s.Find(id)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.root, 0o750); err != nil {
		return err
	}
	_, _ = facades.Orm().Query().Exec(`UPDATE iptv_playlists SET status = 'downloading', updated_at = now() WHERE id = ?`, id)
	s.publish(id)

	var (
		body  io.ReadCloser
		base  *url.URL
		total int64
	)
	open := s.opener(id)
	switch {
	case open != nil:
		rc, err := open(ctx)
		if err != nil {
			return err
		}
		body = rc
	case pl.Origin == "url":
		u, err := s.checkURL(ctx, pl.URL)
		if err != nil {
			return errors.New(userMessage(err))
		}
		res, err := s.download(ctx, u, pl.UserAgent)
		if err != nil {
			return err
		}
		body, base, total = res.Body, u, res.ContentLength
		if res.Request != nil && res.Request.URL != nil {
			base = res.Request.URL
		}
	default:
		f, err := os.Open(s.file(id) + ".src")
		if err != nil {
			return errors.New("The uploaded file is gone. Upload it again.")
		}
		info, _ := f.Stat()
		body, total = f, info.Size()
	}
	defer body.Close()
	if total > s.maxBytes() {
		return fmt.Errorf("The playlist is %d MB; the limit is %d MB (STREAMLY_PLAYLIST_MAX_MB).", total>>20, s.maxBytes()>>20)
	}
	if total > 0 {
		_, _ = facades.Orm().Query().Exec(`UPDATE iptv_playlists SET total_bytes = ? WHERE id = ?`, total, id)
	}

	// Cancel the read when no bytes arrive for a while.
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	counter := &countingReader{r: body, limit: s.maxBytes()}
	idle := time.AfterFunc(playlistIdleTimeout, func() { cancel(errors.New("The playlist server stopped sending data.")) })
	defer idle.Stop()
	counter.onRead = func() { idle.Reset(playlistIdleTimeout) }
	go func() { <-ctx.Done(); body.Close() }() // unblocks a stuck Read

	tmp := s.file(id) + ".tmp"
	removeDB(tmp)
	n, groups, err := s.load(ctx, tmp, &contextReader{ctx: ctx, r: counter}, base, func(channels int64) {
		_, _ = facades.Orm().Query().Exec(`UPDATE iptv_playlists SET bytes = ?, channel_count = ?, updated_at = now() WHERE id = ?`, counter.n.Load(), channels, id)
		s.publish(id)
	})
	if err != nil {
		removeDB(tmp)
		if cause := context.Cause(ctx); cause != nil && !errors.Is(cause, context.Canceled) && !errors.Is(cause, context.DeadlineExceeded) {
			return cause
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		switch {
		case errors.Is(err, errPlaylistTooBig):
			return fmt.Errorf("The playlist is larger than %d MB (STREAMLY_PLAYLIST_MAX_MB).", s.maxBytes()>>20)
		case errors.Is(err, m3u.ErrSingleStream), errors.Is(err, m3u.ErrEmpty):
			return errors.New(capitalize(err.Error()) + ".")
		}
		return err
	}
	// Still wanted? (Deleted while loading.)
	if _, err := s.Find(id); err != nil {
		removeDB(tmp)
		return context.Canceled
	}
	removeDB(s.file(id))
	if err := os.Rename(tmp, s.file(id)); err != nil {
		removeDB(tmp)
		return err
	}
	_ = os.Remove(s.file(id) + ".src")
	if open != nil {
		s.SetOpener(id, nil)
	}
	_, err = facades.Orm().Query().Exec(`UPDATE iptv_playlists SET status = 'ready', error = NULL, bytes = ?, channel_count = ?, group_count = ?,
		refreshed_at = now(), updated_at = now() WHERE id = ?`, counter.n.Load(), n, groups, id)
	s.publish(id)
	s.p.Logger.Info("playlist ready", "playlist_id", id, "channels", n, "groups", groups, "bytes", counter.n.Load())
	return err
}

func removeDB(p string) {
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		_ = os.Remove(p + suffix)
	}
}

func (s *PlaylistService) download(ctx context.Context, u *url.URL, ua string) (*http.Response, error) {
	client := s.egressClient()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	// Some IPTV panels serve the list only to player user agents.
	req.Header.Set("User-Agent", cmp.Or(ua, "VLC/3.0.20 LibVLC/3.0.20"))
	res, err := client.Do(req)
	if err != nil {
		var nerr net.Error
		switch {
		case errors.Is(err, security.ErrBlockedAddress):
			return nil, errors.New("The playlist redirects to a private or local network, which isn't allowed.")
		case errors.As(err, &nerr) && nerr.Timeout():
			return nil, errors.New("The playlist server did not start answering within a minute. Check the link, or try again later.")
		default:
			return nil, fmt.Errorf("Could not download the playlist: %s.", trimErr(err))
		}
	}
	if res.StatusCode/100 != 2 {
		res.Body.Close()
		hint := ""
		switch res.StatusCode {
		case 401, 403:
			hint = " The account may be expired, or the provider blocks this server's IP or User-Agent."
		case 404:
			hint = " Check the link."
		}
		return nil, fmt.Errorf("The playlist server answered %d %s.%s", res.StatusCode, http.StatusText(res.StatusCode), hint)
	}
	return res, nil
}

// egressClient has no overall timeout (big lists take minutes); the caller
// handles idle reads.
func (s *PlaylistService) egressClient() *http.Client {
	c := Sources().egressClient(0)
	c.Transport.(*http.Transport).ResponseHeaderTimeout = playlistHeaderWait
	return c
}

var errPlaylistTooBig = errors.New("playlist too big")

type countingReader struct {
	r      io.Reader
	n      atomic.Int64
	limit  int64
	onRead func()
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if n > 0 {
		if c.n.Add(int64(n)) > c.limit {
			return n, errPlaylistTooBig
		}
		if c.onRead != nil {
			c.onRead()
		}
	}
	return n, err
}

type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (c *contextReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

func (s *PlaylistService) open(file string) (*sql.DB, error) {
	dsn, err := sqlitedb.DSN(file, s.key())
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(4)
	return db, nil
}

// load streams the playlist into a new database file and returns how many
// channels and groups it has. progress is called every couple of seconds.
func (s *PlaylistService) load(ctx context.Context, file string, r io.Reader, base *url.URL, progress func(int64)) (int64, int64, error) {
	db, err := s.open(file)
	if err != nil {
		return 0, 0, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, q := range []string{
		`PRAGMA journal_mode = OFF`, `PRAGMA synchronous = OFF`,
		`CREATE TABLE channels (idx integer PRIMARY KEY, name text NOT NULL, url text NOT NULL, grp text NOT NULL DEFAULT '',
			logo text NOT NULL DEFAULT '', tvg_id text NOT NULL DEFAULT '', ua text NOT NULL DEFAULT '', referer text NOT NULL DEFAULT '', kind text NOT NULL DEFAULT 'live')`,
		`CREATE TABLE groups (name text PRIMARY KEY, count integer NOT NULL, first integer NOT NULL, kind text NOT NULL DEFAULT 'live')`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			return 0, 0, err
		}
	}

	type group struct {
		count, first int64
		kind         string
	}
	groups := map[string]*group{}
	var (
		tx    *sql.Tx
		stmt  *sql.Stmt
		n     int64
		last  = time.Now()
		order []string
	)
	// Rows go in playlistRowsPerInsert at a time: one statement per row
	// spends most of its time crossing into SQLite, not storing.
	const cols = 9
	rowSQL := "(?, ?, ?, ?, ?, ?, ?, ?, ?)"
	multiSQL := `INSERT INTO channels (idx, name, url, grp, logo, tvg_id, ua, referer, kind) VALUES ` +
		strings.TrimSuffix(strings.Repeat(rowSQL+",", playlistRowsPerInsert), ",")
	pendingRows := make([]any, 0, cols*playlistRowsPerInsert)
	begin := func() error {
		var err error
		if tx, err = db.BeginTx(ctx, nil); err != nil {
			return err
		}
		stmt, err = tx.PrepareContext(ctx, multiSQL)
		return err
	}
	flush := func() error {
		if len(pendingRows) == 0 {
			return nil
		}
		var err error
		if len(pendingRows) == cols*playlistRowsPerInsert {
			_, err = stmt.ExecContext(ctx, pendingRows...)
		} else {
			q := `INSERT INTO channels (idx, name, url, grp, logo, tvg_id, ua, referer, kind) VALUES ` +
				strings.TrimSuffix(strings.Repeat(rowSQL+",", len(pendingRows)/cols), ",")
			_, err = tx.ExecContext(ctx, q, pendingRows...)
		}
		pendingRows = pendingRows[:0]
		return err
	}
	commit := func() error {
		if err := flush(); err != nil {
			return err
		}
		stmt.Close()
		return tx.Commit()
	}
	if err := begin(); err != nil {
		return 0, 0, err
	}
	err = m3u.Scan(r, base, func(ch m3u.Channel) error {
		n++
		kind := channelKind(ch.URL)
		pendingRows = append(pendingRows, n, ch.Name, ch.URL, ch.Group, truncate(ch.Logo, 1000), truncate(ch.TvgID, 200), ch.UserAgent, ch.Referer, kind)
		if len(pendingRows) == cols*playlistRowsPerInsert {
			if err := flush(); err != nil {
				return err
			}
		}
		g := groups[ch.Group]
		if g == nil {
			if len(groups) >= playlistMaxGroups {
				return fmt.Errorf("the playlist has more than %d groups", playlistMaxGroups)
			}
			g = &group{first: n, kind: kind}
			groups[ch.Group] = g
			order = append(order, ch.Group)
		}
		g.count++
		if n%playlistBatch == 0 {
			if err := commit(); err != nil {
				return err
			}
			if time.Since(last) > 2*time.Second {
				last = time.Now()
				progress(n)
			}
			return begin()
		}
		return nil
	})
	if err != nil {
		_ = tx.Rollback()
		return 0, 0, err
	}
	if err := commit(); err != nil {
		return 0, 0, err
	}
	tx, err = db.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, err
	}
	for _, name := range order {
		g := groups[name]
		if _, err := tx.ExecContext(ctx, `INSERT INTO groups (name, count, first, kind) VALUES (?, ?, ?, ?)`, name, g.count, g.first, g.kind); err != nil {
			_ = tx.Rollback()
			return 0, 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, 0, err
	}
	for _, q := range []string{`CREATE INDEX channels_grp ON channels (grp, idx)`, `CREATE INDEX channels_kind ON channels (kind, idx)`} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			return 0, 0, err
		}
	}
	return n, int64(len(groups)), nil
}

// channelKind tells films and series apart from live channels by the Xtream
// Codes URL layout most IPTV panels use (/movie/…, /series/…).
func channelKind(raw string) string {
	i := strings.Index(raw, "://")
	if i < 0 {
		return "live"
	}
	rest := raw[i+3:]
	if j := strings.IndexByte(rest, '/'); j >= 0 {
		rest = rest[j:]
	}
	switch {
	case strings.HasPrefix(rest, "/movie/"):
		return "movie"
	case strings.HasPrefix(rest, "/series/"):
		return "series"
	}
	return "live"
}

func (s *PlaylistService) ready(id string) (*sql.DB, error) {
	pl, err := s.Find(id)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(s.file(id)); err != nil {
		if pl.Status == "failed" {
			return nil, &ConflictError{Message: "This playlist could not be read: " + deref(pl.Error)}
		}
		return nil, &ConflictError{Message: "This playlist is still downloading."}
	}
	return s.open(s.file(id))
}

// Groups lists the playlist's groups in playlist order, with counts.
func (s *PlaylistService) Groups(ctx context.Context, id, kind string) ([]PlaylistGroup, error) {
	db, err := s.ready(id)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	q, args := `SELECT name, count FROM groups`, []any{}
	if kind != "" {
		q += ` WHERE kind = ?`
		args = append(args, kind)
	}
	rows, err := db.QueryContext(ctx, q+` ORDER BY first`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PlaylistGroup{}
	for rows.Next() {
		var g PlaylistGroup
		if err := rows.Scan(&g.Name, &g.Count); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// Kinds counts live channels, films and series.
func (s *PlaylistService) Kinds(ctx context.Context, id string) (map[string]int64, error) {
	db, err := s.ready(id)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.QueryContext(ctx, `SELECT kind, SUM(count) FROM groups GROUP BY kind`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{"live": 0, "movie": 0, "series": 0}
	for rows.Next() {
		var k string
		var c int64
		if err := rows.Scan(&k, &c); err != nil {
			return nil, err
		}
		out[k] += c
	}
	return out, rows.Err()
}

// Channels returns one page of channels and the total that match.
func (s *PlaylistService) Channels(ctx context.Context, id string, q ChannelQuery) ([]PlaylistChannel, int64, error) {
	db, err := s.ready(id)
	if err != nil {
		return nil, 0, err
	}
	defer db.Close()
	q.PerPage = min(max(q.PerPage, 1), playlistMaxPerPage)
	q.Page = max(q.Page, 1)
	where, args := []string{}, []any{}
	if q.Group != "" {
		where = append(where, "grp = ?")
		args = append(args, q.Group)
	}
	if q.Kind != "" {
		where = append(where, "kind = ?")
		args = append(args, q.Kind)
	}
	if s := strings.TrimSpace(q.Search); s != "" {
		where = append(where, "name LIKE ? ESCAPE '\\'")
		args = append(args, "%"+likeEscape(s)+"%")
	}
	cond := ""
	if len(where) > 0 {
		cond = " WHERE " + strings.Join(where, " AND ")
	}
	var total int64
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM channels`+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := db.QueryContext(ctx, `SELECT idx, name, url, grp, logo, tvg_id, kind FROM channels`+cond+` ORDER BY idx LIMIT ? OFFSET ?`,
		append(args, q.PerPage, (q.Page-1)*q.PerPage)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []PlaylistChannel{}
	for rows.Next() {
		var c PlaylistChannel
		var raw string
		if err := rows.Scan(&c.Index, &c.Name, &raw, &c.Group, &c.Logo, &c.TvgID, &c.Kind); err != nil {
			return nil, 0, err
		}
		if u, err := url.Parse(raw); err == nil {
			c.DisplayURL = DisplayURL(maskXtreamPath(u))
		}
		out = append(out, c)
	}
	return out, total, rows.Err()
}

// maskXtreamPath hides the account in Xtream Codes stream paths:
// /live/USER/PASS/123.ts, /movie/USER/PASS/9.mkv and /USER/PASS/123.
func maskXtreamPath(u *url.URL) *url.URL {
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	i := -1
	switch {
	case len(parts) == 4 && (parts[0] == "live" || parts[0] == "movie" || parts[0] == "series" || parts[0] == "timeshift"):
		i = 1
	case len(parts) == 3 && isStreamID(parts[2]):
		i = 0
	}
	if i < 0 {
		return u
	}
	c := *u
	parts[i], parts[i+1] = "****", "****"
	c.Path = "/" + strings.Join(parts, "/")
	c.RawPath = ""
	return &c
}

// isStreamID matches "123" or "123.ts".
func isStreamID(s string) bool {
	s, _, _ = strings.Cut(s, ".")
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// ImportFromPlaylist creates sources for chosen channels (by index), or for
// a whole group when indexes is empty.
func (s *PlaylistService) ImportFromPlaylist(ctx context.Context, id string, indexes []int64, group, userID string) ([]ChannelImportResult, error) {
	db, err := s.ready(id)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	pl, _ := s.Find(id)
	var rows *sql.Rows
	switch {
	case len(indexes) > 0:
		if len(indexes) > MaxImportChannels {
			return nil, fieldError("indexes", fmt.Sprintf("Choose up to %d channels at a time.", MaxImportChannels))
		}
		marks := strings.TrimSuffix(strings.Repeat("?,", len(indexes)), ",")
		args := make([]any, len(indexes))
		for i, v := range indexes {
			args[i] = v
		}
		rows, err = db.QueryContext(ctx, `SELECT name, url, ua, referer FROM channels WHERE idx IN (`+marks+`) ORDER BY idx`, args...)
	case group != "":
		var count int64
		_ = db.QueryRowContext(ctx, `SELECT count FROM groups WHERE name = ?`, group).Scan(&count)
		if count > MaxImportChannels {
			return nil, fieldError("group", fmt.Sprintf("This group has %d channels; import up to %d at a time by choosing them.", count, MaxImportChannels))
		}
		rows, err = db.QueryContext(ctx, `SELECT name, url, ua, referer FROM channels WHERE grp = ? ORDER BY idx`, group)
	default:
		return nil, fieldError("indexes", "Choose channels to add.")
	}
	if err != nil {
		return nil, err
	}
	var channels []ImportChannel
	for rows.Next() {
		var c ImportChannel
		if err := rows.Scan(&c.Name, &c.URL, &c.UserAgent, &c.Referer); err != nil {
			rows.Close()
			return nil, err
		}
		if c.UserAgent == "" && pl != nil {
			c.UserAgent = pl.UserAgent
		}
		channels = append(channels, c)
	}
	rows.Close()
	if len(channels) == 0 {
		return nil, fieldError("indexes", "None of the chosen channels are in this playlist any more. Reload it.")
	}
	return Sources().ImportChannels(ctx, channels, userID)
}

// Channel returns one channel with its full URL (credentials included).
func (s *PlaylistService) Channel(ctx context.Context, id string, index int64) (*m3u.Channel, error) {
	db, err := s.ready(id)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	var ch m3u.Channel
	err = db.QueryRowContext(ctx, `SELECT name, url, grp, ua, referer FROM channels WHERE idx = ?`, index).
		Scan(&ch.Name, &ch.URL, &ch.Group, &ch.UserAgent, &ch.Referer)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if ch.UserAgent == "" {
		if pl, err := s.Find(id); err == nil {
			ch.UserAgent = pl.UserAgent
		}
	}
	return &ch, nil
}

// ChannelPreview plays a playlist channel in the panel (through the same
// light preview as sources), after the egress check a source would get.
func (s *PlaylistService) ChannelPreview(id string, index int64) PreviewInput {
	return func(ctx context.Context) (ffmpeg.InputSpec, string, error) {
		ch, err := s.Channel(ctx, id, index)
		if err != nil {
			return ffmpeg.InputSpec{}, "", err
		}
		typ := sourceTypeForURL(ch.URL)
		schemes := schemesByType[typ]
		u, err := s.p.Policy.CheckURL(ctx, ch.URL, schemes...)
		if err != nil {
			if errors.Is(err, security.ErrBlockedAddress) {
				return ffmpeg.InputSpec{}, "", &ConflictError{Message: "This channel points to a private or local network, which isn't allowed."}
			}
			return ffmpeg.InputSpec{}, "", &ConflictError{Message: capitalize(err.Error()) + "."}
		}
		in := ffmpeg.InputSpec{Type: ffmpeg.InputType(typ), URL: u.String(), Timeout: 15 * time.Second, Reconnect: true,
			UserAgent: ch.UserAgent, Referer: ch.Referer, HasAudio: true, HasVideo: true}
		if typ == "hls" {
			in.Playlist = isHLSInput(in.URL, nil)
		}
		return in, ch.Name, nil
	}
}

// WriteM3U writes a ready playlist back out as M3U text (the stored file is
// encrypted with this server's key, so a migration sends this instead).
func (s *PlaylistService) WriteM3U(ctx context.Context, id string, w io.Writer) (int64, error) {
	db, err := s.ready(id)
	if err != nil {
		return 0, err
	}
	defer db.Close()
	rows, err := db.QueryContext(ctx, `SELECT name, url, grp, logo, tvg_id, ua, referer FROM channels ORDER BY idx`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	bw := bufio.NewWriterSize(w, 256<<10)
	attr := func(v string) string { return strings.NewReplacer(`"`, "'", "\r", " ", "\n", " ").Replace(v) }
	line := func(v string) string { return strings.NewReplacer("\r", " ", "\n", " ").Replace(v) }
	_, _ = bw.WriteString("#EXTM3U\n")
	var n int64
	for rows.Next() {
		var name, u, grp, logo, tvg, ua, ref string
		if err := rows.Scan(&name, &u, &grp, &logo, &tvg, &ua, &ref); err != nil {
			return n, err
		}
		bw.WriteString("#EXTINF:-1")
		if tvg != "" {
			bw.WriteString(` tvg-id="` + attr(tvg) + `"`)
		}
		if logo != "" {
			bw.WriteString(` tvg-logo="` + attr(logo) + `"`)
		}
		if grp != "" {
			bw.WriteString(` group-title="` + attr(grp) + `"`)
		}
		bw.WriteString("," + line(name) + "\n")
		if ua != "" {
			bw.WriteString("#EXTVLCOPT:http-user-agent=" + line(ua) + "\n")
		}
		if ref != "" {
			bw.WriteString("#EXTVLCOPT:http-referrer=" + line(ref) + "\n")
		}
		if _, err := bw.WriteString(line(u) + "\n"); err != nil {
			return n, err
		}
		n++
	}
	if err := rows.Err(); err != nil {
		return n, err
	}
	return n, bw.Flush()
}
