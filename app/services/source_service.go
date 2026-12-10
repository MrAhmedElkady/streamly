package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/goravel/framework/support/carbon"

	"streamly/app/facades"
	"streamly/app/models"
	"streamly/app/platform"
	"streamly/internal/ffmpeg"
	"streamly/internal/security"
)

type SourceInput struct {
	Name     string               `json:"name"`
	Type     string               `json:"type"`
	URL      string               `json:"url"`
	FilePath string               `json:"file_path"`
	AssetIDs []string             `json:"asset_ids"` // playlist: videos in play order
	Options  models.SourceOptions `json:"options"`
	// Account saving the source: files and playlist videos must be theirs.
	// Unset = system.
	Account Account `json:"-"`
}

type SourceService struct {
	p     *platform.Platform
	probe chan struct{} // bounds concurrent probes
}

var sourceServiceInstance *SourceService

func Sources() *SourceService {
	if sourceServiceInstance == nil {
		sourceServiceInstance = &SourceService{p: platform.Get(), probe: make(chan struct{}, 4)}
	}
	return sourceServiceInstance
}

var schemesByType = map[string][]string{
	"hls":  {"http", "https"},
	"rtmp": {"rtmp", "rtmps"},
	"srt":  {"srt"},
}

// normalize validates input and returns the model fields to store.
func (s *SourceService) normalize(ctx context.Context, in SourceInput, src *models.Source) error {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 120 {
		return fieldError("name", "Enter a name up to 120 characters.")
	}
	if in.Options.TimeoutSeconds == 0 {
		in.Options.TimeoutSeconds = 15
	}
	if in.Options.TimeoutSeconds < 3 || in.Options.TimeoutSeconds > 120 {
		return fieldError("options.timeout_seconds", "Timeout must be between 3 and 120 seconds.")
	}
	if in.Type == "hls" {
		if err := validHeader(in.Options.UserAgent, 512); err != nil {
			return fieldError("options.user_agent", "User-Agent "+err.Error())
		}
		if in.Options.Referer != "" {
			if err := validHeader(in.Options.Referer, 2048); err != nil {
				return fieldError("options.referer", "Referer "+err.Error())
			}
			if u, err := url.Parse(in.Options.Referer); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				return fieldError("options.referer", "Referer must be an http(s) address.")
			}
		}
	} else {
		in.Options.UserAgent, in.Options.Referer = "", ""
	}
	src.Name, src.Type, src.Options = in.Name, in.Type, in.Options

	switch in.Type {
	case "hls", "rtmp", "srt":
		raw := strings.TrimSpace(in.URL)
		if len(raw) > 2048 {
			return fieldError("url", "URL is too long.")
		}
		u, err := s.p.Policy.CheckURL(ctx, raw, schemesByType[in.Type]...)
		if err != nil {
			if errors.Is(err, security.ErrBlockedAddress) {
				return fieldError("url", "This address points to a private or local network, which isn't allowed.")
			}
			return fieldError("url", capitalize(err.Error())+".")
		}
		sealed, version, err := Seal(u.String())
		if err != nil {
			return err
		}
		display := DisplayURL(u)
		src.URL, src.FilePath, src.SecretCiphertext, src.SecretKeyVersion = &display, nil, &sealed, &version
	case "file":
		abs, err := s.ResolveMediaPath(in.FilePath)
		if err != nil {
			return fieldError("file_path", err.Error())
		}
		rel, _ := filepath.Rel(s.p.MediaRoot, abs)
		if acc := in.Account; acc.UserID != "" && !acc.All {
			var n int64
			_ = facades.Orm().Query().Raw(`SELECT count(*) FROM media_assets WHERE storage_path = ? AND owner_id = ? AND deleted_at IS NULL`, rel, acc.Tenant()).Scan(&n)
			if n == 0 {
				return fieldError("file_path", "That file doesn't exist in your media library.")
			}
		}
		src.FilePath, src.URL, src.SecretCiphertext, src.SecretKeyVersion = &rel, nil, nil, nil
	case "playlist":
		if len(in.AssetIDs) == 0 || len(in.AssetIDs) > 200 {
			return fieldError("asset_ids", "Choose between 1 and 200 videos.")
		}
		for _, id := range in.AssetIDs {
			a, err := Media().Find(id)
			if err != nil || a.Kind != "video" || (in.Account.UserID != "" && !in.Account.Owns("media_assets", id)) {
				return fieldError("asset_ids", "Playlists can only contain videos from the media library.")
			}
		}
		src.URL, src.FilePath, src.SecretCiphertext, src.SecretKeyVersion = nil, nil, nil, nil
		src.PendingPlaylist = in.AssetIDs
	default:
		return fieldError("type", "Choose HLS, RTMP, SRT, a file or a playlist.")
	}
	return nil
}

// savePlaylist creates or replaces the playlist behind a playlist source.
func (s *SourceService) savePlaylist(src *models.Source) error {
	ids := src.PendingPlaylist
	if ids == nil {
		return nil
	}
	q := facades.Orm().Query()
	if src.PlaylistID == nil {
		id := models.NewID()
		if _, err := q.Exec(`INSERT INTO playlists (id, name, loop, owner_id) VALUES (?, ?, ?, ?)`, id, src.Name, src.Options.Loop, src.OwnerID); err != nil {
			return err
		}
		src.PlaylistID = &id
	} else {
		_, _ = q.Exec(`UPDATE playlists SET name = ?, loop = ?, updated_at = now() WHERE id = ?`, src.Name, src.Options.Loop, *src.PlaylistID)
	}
	if _, err := q.Exec(`DELETE FROM playlist_items WHERE playlist_id = ?`, *src.PlaylistID); err != nil {
		return err
	}
	for i, a := range ids {
		if _, err := q.Exec(`INSERT INTO playlist_items (id, playlist_id, media_asset_id, position) VALUES (?, ?, ?, ?)`,
			models.NewID(), *src.PlaylistID, a, i); err != nil {
			return err
		}
	}
	return nil
}

// PlaylistAssets returns the playlist's asset ids in order.
func (s *SourceService) PlaylistAssets(src *models.Source) []string {
	var ids []string
	if src.PlaylistID != nil {
		_ = facades.Orm().Query().Raw(`SELECT media_asset_id FROM playlist_items WHERE playlist_id = ? ORDER BY position`, *src.PlaylistID).Pluck("media_asset_id", &ids)
	}
	if ids == nil {
		ids = []string{}
	}
	return ids
}

// writeConcatList writes the FFmpeg concat list for a playlist source.
func (s *SourceService) writeConcatList(src *models.Source) (string, error) {
	m := Media()
	var lines []string
	for _, id := range s.PlaylistAssets(src) {
		a, err := m.Find(id)
		if err != nil {
			continue
		}
		p := m.Abs(a.StoragePath)
		if strings.ContainsAny(p, "'\n") {
			continue
		}
		lines = append(lines, "file '"+p+"'")
	}
	if len(lines) == 0 {
		return "", errors.New("the playlist has no videos left")
	}
	dir := filepath.Join(s.p.MediaRoot, ".playlists")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", err
	}
	path := filepath.Join(dir, src.ID+".txt")
	return path, os.WriteFile(path, []byte("ffconcat version 1.0\n"+strings.Join(lines, "\n")+"\n"), 0o640)
}

func (s *SourceService) Create(ctx context.Context, in SourceInput, userID string) (*models.Source, error) {
	src, err := s.create(ctx, in, userID)
	if err != nil {
		return nil, err
	}
	s.ProbeAsync(src.ID)
	return src, nil
}

// create validates and stores a source without probing it.
func (s *SourceService) create(ctx context.Context, in SourceInput, userID string) (*models.Source, error) {
	if err := CheckCreate(userID, "sources", 1); err != nil {
		return nil, err
	}
	src := &models.Source{Model: models.Model{ID: models.NewID()}, HealthStatus: "unknown", CreatedBy: &userID, OwnerID: OwnerFor(userID)}
	if err := s.normalize(ctx, in, src); err != nil {
		return nil, err
	}
	if err := s.savePlaylist(src); err != nil {
		return nil, err
	}
	if err := facades.Orm().Query().Create(src); err != nil {
		return nil, err
	}
	return src, nil
}

func (s *SourceService) Update(ctx context.Context, id string, in SourceInput) (*models.Source, error) {
	src, err := s.Find(id)
	if err != nil {
		return nil, err
	}
	// An empty URL on update keeps the stored one (the client never sees it).
	if in.Type == src.Type && in.Type != "file" && strings.TrimSpace(in.URL) == "" {
		full, err := s.FullURL(src)
		if err != nil {
			return nil, err
		}
		in.URL = full
	}
	if err := s.normalize(ctx, in, src); err != nil {
		return nil, err
	}
	src.Probe, src.HealthStatus, src.LastError = nil, "unknown", nil
	if err := s.savePlaylist(src); err != nil {
		return nil, err
	}
	if _, err := facades.Orm().Query().Model(src).Select("*").Update(src); err != nil {
		return nil, err
	}
	s.ProbeAsync(src.ID)
	StopPreview(src.ID)
	return src, nil
}

func (s *SourceService) Find(id string) (*models.Source, error) {
	var src models.Source
	if err := facades.Orm().Query().Where("id", id).First(&src); err != nil || src.ID == "" {
		return nil, ErrNotFound
	}
	return &src, nil
}

func (s *SourceService) Delete(id string) error {
	src, err := s.Find(id)
	if err != nil {
		return err
	}
	inUse, err := facades.Orm().Query().Table("broadcast_sources").
		Join("JOIN broadcasts b ON b.id = broadcast_sources.broadcast_id AND b.deleted_at IS NULL").
		Where("broadcast_sources.source_id", id).Exists()
	if err != nil {
		return err
	}
	if inUse {
		return &ConflictError{Message: "This source is used by a broadcast. Remove it from those broadcasts first."}
	}
	StopPreview(src.ID)
	_, err = facades.Orm().Query().Delete(src)
	return err
}

// FullURL decrypts the stored URL (with credentials and tokens).
func (s *SourceService) FullURL(src *models.Source) (string, error) {
	if src.SecretCiphertext == nil || src.SecretKeyVersion == nil {
		return "", ErrSecretUnavailable
	}
	return Open(*src.SecretCiphertext, *src.SecretKeyVersion)
}

// Input builds the FFmpeg input spec for a source.
func (s *SourceService) Input(src *models.Source) (ffmpeg.InputSpec, error) {
	in := ffmpeg.InputSpec{
		Type:      ffmpeg.InputType(src.Type),
		Timeout:   time.Duration(src.Options.TimeoutSeconds) * time.Second,
		Reconnect: src.Options.Reconnect,
		Loop:      src.Options.Loop,
		UserAgent: src.Options.UserAgent,
		Referer:   src.Options.Referer,
		HasAudio:  true,
		HasVideo:  true,
	}
	if src.Probe != nil {
		in.HasAudio, in.HasVideo = src.Probe.Audio != nil, src.Probe.Video != nil
	}
	if src.Type == "playlist" {
		list, err := s.writeConcatList(src)
		if err != nil {
			return in, err
		}
		in.Type, in.URL = ffmpeg.InputConcat, list
		return in, nil
	}
	if src.Type == "file" {
		abs, err := s.ResolveMediaPath(deref(src.FilePath))
		if err != nil {
			return in, err
		}
		in.URL = abs
		return in, nil
	}
	full, err := s.FullURL(src)
	if err != nil {
		return in, err
	}
	in.URL = full
	in.Playlist = isHLSInput(full, src.Probe)
	return in, nil
}

// isHLSInput tells an HLS playlist from a plain HTTP stream (IPTV panels
// often serve MPEG-TS at /USER/PASS/ID with no extension). The probe knows;
// without one, the URL's extension decides.
func isHLSInput(raw string, probe *ffmpeg.MediaInfo) bool {
	if probe != nil && probe.FormatName != "" {
		return strings.Contains(probe.FormatName, "hls")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	p := strings.ToLower(u.Path)
	return strings.HasSuffix(p, ".m3u8") || strings.HasSuffix(p, ".m3u") || strings.Contains(strings.ToLower(u.RawQuery), "m3u8")
}

// ProbeAsync runs ffprobe in the background and publishes the result.
func (s *SourceService) ProbeAsync(id string) {
	go func() {
		s.probe <- struct{}{}
		defer func() { <-s.probe }()
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		if _, err := s.ProbeNow(ctx, id); err != nil && !errors.Is(err, ErrNotFound) {
			s.p.Logger.Warn("source probe failed", "source_id", id, "error", err)
		}
	}()
}

// ProbeNow runs ffprobe and stores the result.
func (s *SourceService) ProbeNow(ctx context.Context, id string) (*models.Source, error) {
	src, err := s.Find(id)
	if err != nil {
		return nil, err
	}
	in, err := s.Input(src)
	var info *ffmpeg.MediaInfo
	if err == nil && src.Type == "hls" {
		// Never take an IPTV account's only connection from a broadcast or
		// preview: report it busy and keep the last result.
		release, gerr := IPTVGuard().Acquire(in.URL, ConnProbe, "probe:"+src.ID, src.Name, nil)
		if gerr != nil {
			return nil, gerr
		}
		defer release()
	}
	if err == nil {
		var env []string
		if env, err = s.p.FFmpegEnv(); err == nil {
			whitelist := map[string]string{
				"hls": "http,https,tcp,tls,crypto,hls,httpproxy,data", "rtmp": "rtmp,rtmps,tcp,tls", "srt": "srt,udp", "file": "file", "playlist": "file",
			}[src.Type]
			if src.Type == "playlist" {
				// probe the first video; the list itself is a concat file
				if ids := s.PlaylistAssets(src); len(ids) > 0 {
					if a, ferr := Media().Find(ids[0]); ferr == nil {
						in.URL = Media().Abs(a.StoragePath)
					}
				}
			}
			info, err = ffmpeg.Probe(ctx, ffmpeg.ExecRunner{}, s.p.FFprobePath, in.URL, ffmpeg.ProbeOptions{
				Timeout: in.Timeout + 5*time.Second, Env: env, ProtocolWhitelist: whitelist,
				UserAgent: in.UserAgent, Referer: in.Referer,
			})
		}
	}
	now := carbon.NewDateTime(carbon.Now())
	update := map[string]any{"last_checked_at": now}
	if err != nil {
		msg := ffmpeg.NewClassifier(in.URL).Redact(err.Error())
		update["health_status"], update["last_error"] = "unreachable", msg
		if src.HealthStatus != "unreachable" {
			Notify().Emit(NotificationEvent{Type: "source.unavailable", Title: src.Name + " can't be reached", Body: msg,
				Link: "/sources", DedupeKey: src.ID, Data: map[string]any{"source_id": src.ID, "error": msg}})
		}
		src.HealthStatus, src.LastError = "unreachable", &msg
	} else {
		probeJSON, _ := json.Marshal(info)
		update["health_status"], update["last_error"], update["probe"] = "healthy", nil, string(probeJSON)
		src.HealthStatus, src.LastError, src.Probe = "healthy", nil, info
	}
	src.LastCheckedAt = now
	if _, uerr := facades.Orm().Query().Model(&models.Source{}).Where("id", id).Update(update); uerr != nil {
		return nil, uerr
	}
	s.p.Hub.Publish("sources", "source.probed", SourceResource(src), false)
	return src, nil
}

// ResolveMediaPath maps a path relative to the media root to an absolute
// path, refusing traversal and symlinks that escape the root.
func (s *SourceService) ResolveMediaPath(rel string) (string, error) {
	rel = strings.TrimSpace(rel)
	if rel == "" {
		return "", errors.New("Choose a file.")
	}
	root, err := filepath.Abs(s.p.MediaRoot)
	if err != nil {
		return "", err
	}
	abs := filepath.Join(root, filepath.Clean("/"+rel))
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", errors.New("That file doesn't exist in the media folder.")
	}
	realRoot, _ := filepath.EvalSymlinks(root)
	if real != realRoot && !strings.HasPrefix(real, realRoot+string(os.PathSeparator)) {
		return "", errors.New("That file is outside the media folder.")
	}
	info, err := os.Stat(real)
	if err != nil || !info.Mode().IsRegular() {
		return "", errors.New("That path is not a regular file.")
	}
	return real, nil
}

// DisplayURL hides credentials and token-like query values.
func DisplayURL(u *url.URL) string {
	c := *u
	if c.User != nil {
		c.User = url.UserPassword("****", "****")
	}
	q := c.Query()
	for k := range q {
		switch strings.ToLower(k) {
		case "key", "token", "sig", "signature", "auth", "secret", "password", "pass", "st", "e", "hdnts", "hdnea":
			q.Set(k, "****")
		}
	}
	c.RawQuery = q.Encode()
	return strings.ReplaceAll(c.String(), "%2A%2A%2A%2A", "****")
}

func SourceResource(s *models.Source) map[string]any {
	return map[string]any{
		"id": s.ID, "name": s.Name, "type": s.Type, "url": deref(s.URL), "file_path": deref(s.FilePath), "playlist_id": s.PlaylistID,
		"asset_ids": Sources().PlaylistAssets(s),
		"options":   s.Options, "probe": s.Probe, "health_status": s.HealthStatus, "last_error": s.LastError,
		"last_checked_at": s.LastCheckedAt, "created_at": s.CreatedAt, "updated_at": s.UpdatedAt,
	}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

var _ = fmt.Sprintf

// validHeader rejects header values that are too long or could inject other
// headers or FFmpeg options (control characters, newlines).
func validHeader(v string, max int) error {
	if len(v) > max {
		return fmt.Errorf("must be at most %d characters.", max)
	}
	for _, r := range v {
		if r < 0x20 || r == 0x7f {
			return errors.New("must not contain control characters.")
		}
	}
	return nil
}
