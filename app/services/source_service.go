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
	Options  models.SourceOptions `json:"options"`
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
		src.FilePath, src.URL, src.SecretCiphertext, src.SecretKeyVersion = &rel, nil, nil, nil
	default:
		return fieldError("type", "Choose HLS, RTMP, SRT or file.")
	}
	return nil
}

func (s *SourceService) Create(ctx context.Context, in SourceInput, userID string) (*models.Source, error) {
	src := &models.Source{Model: models.Model{ID: models.NewID()}, HealthStatus: "unknown", CreatedBy: &userID}
	if err := s.normalize(ctx, in, src); err != nil {
		return nil, err
	}
	if err := facades.Orm().Query().Create(src); err != nil {
		return nil, err
	}
	s.ProbeAsync(src.ID)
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
	if _, err := facades.Orm().Query().Model(src).Select("*").Update(src); err != nil {
		return nil, err
	}
	s.ProbeAsync(src.ID)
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
		HasAudio:  true,
		HasVideo:  true,
	}
	if src.Probe != nil {
		in.HasAudio, in.HasVideo = src.Probe.Audio != nil, src.Probe.Video != nil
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
	return in, nil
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
	if err == nil {
		var env []string
		if env, err = s.p.FFmpegEnv(); err == nil {
			whitelist := map[string]string{
				"hls": "http,https,tcp,tls,crypto,hls,httpproxy,data", "rtmp": "rtmp,rtmps,tcp,tls", "srt": "srt,udp", "file": "file",
			}[src.Type]
			info, err = ffmpeg.Probe(ctx, ffmpeg.ExecRunner{}, s.p.FFprobePath, in.URL, ffmpeg.ProbeOptions{
				Timeout: in.Timeout + 5*time.Second, Env: env, ProtocolWhitelist: whitelist,
			})
		}
	}
	now := carbon.NewDateTime(carbon.Now())
	update := map[string]any{"last_checked_at": now}
	if err != nil {
		msg := ffmpeg.NewClassifier(in.URL).Redact(err.Error())
		update["health_status"], update["last_error"] = "unreachable", msg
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
		"id": s.ID, "name": s.Name, "type": s.Type, "url": deref(s.URL), "file_path": deref(s.FilePath),
		"options": s.Options, "probe": s.Probe, "health_status": s.HealthStatus, "last_error": s.LastError,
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
