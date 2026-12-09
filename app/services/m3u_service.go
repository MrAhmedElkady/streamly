package services

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"streamly/app/models"
	"streamly/internal/ffmpeg"
	"streamly/internal/hls"
	"streamly/internal/m3u"
	"streamly/internal/security"
)

// IPTV / M3U channel playlists: read one (from a URL or pasted text) and
// turn chosen channels into sources.

const (
	m3uMaxBytes     = 16 << 20 // fetched by URL; big IPTV lists run to a few MB
	m3uMaxContent   = 3 << 20  // pasted or uploaded (the API body limit is 4 MB)
	m3uFetchTimeout = 30 * time.Second
	// MaxImportChannels is how many channels one import may create.
	MaxImportChannels = 200
)

// M3UInput is either a playlist URL or its text.
type M3UInput struct {
	URL     string `json:"url"`
	Content string `json:"content"`
}

// ReadM3U fetches (through the egress policy) or reads a playlist and
// returns its channels.
func (s *SourceService) ReadM3U(ctx context.Context, in M3UInput) ([]m3u.Channel, error) {
	var (
		body io.Reader
		base *url.URL
	)
	switch {
	case strings.TrimSpace(in.URL) != "":
		u, err := s.p.Policy.CheckURL(ctx, strings.TrimSpace(in.URL), "http", "https")
		if err != nil {
			if errors.Is(err, security.ErrBlockedAddress) {
				return nil, fieldError("url", "This address points to a private or local network, which isn't allowed.")
			}
			return nil, fieldError("url", capitalize(err.Error())+".")
		}
		text, err := s.fetchM3U(ctx, u)
		if err != nil {
			return nil, fieldError("url", err.Error())
		}
		body, base = strings.NewReader(text), u
	case in.Content != "":
		if len(in.Content) > m3uMaxContent {
			return nil, fieldError("content", "Pasted or uploaded playlists can be up to 3 MB. Use the playlist URL for bigger lists.")
		}
		body = strings.NewReader(in.Content)
	default:
		return nil, fieldError("url", "Enter the playlist URL, or paste or upload the playlist.")
	}

	channels, err := m3u.Parse(body, base)
	if err != nil {
		field := "content"
		if base != nil {
			field = "url"
		}
		return nil, fieldError(field, capitalize(err.Error())+".")
	}
	return channels, nil
}

// egressClient fetches over HTTP(S) through the egress policy: every
// connection, redirects included, is checked against private ranges after
// DNS resolution.
func (s *SourceService) egressClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			DialContext:           s.p.Policy.DialContext,
			Proxy:                 nil,
			TLSHandshakeTimeout:   10 * time.Second,
			ResponseHeaderTimeout: 15 * time.Second,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
				return errors.New("redirect to a non-http address")
			}
			return nil
		},
	}
}

func (s *SourceService) fetchM3U(ctx context.Context, u *url.URL) (string, error) {
	client := s.egressClient(m3uFetchTimeout)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	// Some IPTV panels serve the list only to player user agents.
	req.Header.Set("User-Agent", "VLC/3.0.20 LibVLC/3.0.20")
	res, err := client.Do(req)
	if err != nil {
		var nerr net.Error
		switch {
		case errors.Is(err, security.ErrBlockedAddress):
			return "", errors.New("The playlist redirects to a private or local network, which isn't allowed.")
		case errors.As(err, &nerr) && nerr.Timeout():
			return "", errors.New("The playlist server did not answer in time.")
		default:
			return "", fmt.Errorf("Could not download the playlist: %s.", trimErr(err))
		}
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return "", fmt.Errorf("The playlist server answered %d %s.", res.StatusCode, http.StatusText(res.StatusCode))
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, m3uMaxBytes+1))
	if err != nil {
		return "", fmt.Errorf("Could not download the playlist: %s.", trimErr(err))
	}
	if len(data) > m3uMaxBytes {
		return "", errors.New("The playlist is larger than 16 MB.")
	}
	return string(data), nil
}

func trimErr(err error) string {
	msg := err.Error()
	if i := strings.LastIndex(msg, ": "); i >= 0 {
		msg = msg[i+2:]
	}
	return msg
}

// ImportChannel is one channel to create as a source.
type ImportChannel struct {
	Name      string `json:"name"`
	URL       string `json:"url"`
	UserAgent string `json:"user_agent"`
	Referer   string `json:"referer"`
}

// ChannelImportResult reports each channel: the new source, or why it failed.
type ChannelImportResult struct {
	Name   string         `json:"name"`
	Source map[string]any `json:"source,omitempty"`
	Error  string         `json:"error,omitempty"`
}

// ImportChannels creates one source per channel and probes them one at a
// time in the background: many IPTV accounts allow a single connection, so
// parallel probes would mark good channels unreachable.
func (s *SourceService) ImportChannels(ctx context.Context, channels []ImportChannel, userID string) ([]ChannelImportResult, error) {
	if len(channels) == 0 || len(channels) > MaxImportChannels {
		return nil, fieldError("channels", fmt.Sprintf("Choose between 1 and %d channels.", MaxImportChannels))
	}
	results := make([]ChannelImportResult, 0, len(channels))
	var created []string
	for _, ch := range channels {
		in := SourceInput{Name: ch.Name, URL: ch.URL, Type: sourceTypeForURL(ch.URL),
			Options: models.SourceOptions{TimeoutSeconds: 15, Reconnect: true, UserAgent: ch.UserAgent, Referer: ch.Referer}}
		src, err := s.create(ctx, in, userID)
		if err != nil {
			results = append(results, ChannelImportResult{Name: ch.Name, Error: userMessage(err)})
			continue
		}
		created = append(created, src.ID)
		results = append(results, ChannelImportResult{Name: ch.Name, Source: SourceResource(src)})
	}
	if len(created) > 0 {
		go s.probeInOrder(created)
	}
	return results, nil
}

func (s *SourceService) probeInOrder(ids []string) {
	for _, id := range ids {
		s.probe <- struct{}{}
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		if _, err := s.ProbeNow(ctx, id); err != nil && !errors.Is(err, ErrNotFound) {
			s.p.Logger.Warn("source probe failed", "source_id", id, "error", err)
		}
		cancel()
		<-s.probe
	}
}

func sourceTypeForURL(raw string) string {
	switch {
	case strings.HasPrefix(raw, "rtmp://"), strings.HasPrefix(raw, "rtmps://"):
		return "rtmp"
	case strings.HasPrefix(raw, "srt://"):
		return "srt"
	default:
		return "hls" // http(s): HLS playlists and plain MPEG-TS streams alike
	}
}

// PinHLSVariant replaces an HLS master playlist URL with the one variant that
// suits an output of maxHeight lines (0 = the highest), so FFmpeg downloads
// and decodes a single stream (see internal/hls). On any problem the input is
// left as it was: this only ever makes the input lighter.
func (s *SourceService) PinHLSVariant(ctx context.Context, in *ffmpeg.InputSpec, maxHeight int) {
	if in.Type != ffmpeg.InputHLS || !in.Playlist {
		return // a plain stream: fetching it would only cost a connection
	}
	u, err := url.Parse(in.URL)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, in.URL, nil)
	if err != nil {
		return
	}
	req.Header.Set("User-Agent", cmp.Or(in.UserAgent, "Lavf/62"))
	if in.Referer != "" {
		req.Header.Set("Referer", in.Referer)
	}
	res, err := s.egressClient(10 * time.Second).Do(req)
	if err != nil {
		return
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return
	}
	// Relative variant URIs resolve against the final URL after redirects.
	if res.Request != nil && res.Request.URL != nil {
		u = res.Request.URL
	}
	if pick, ok := hls.PickVariant(string(body), u, maxHeight); ok {
		s.p.Logger.Info("hls variant pinned", "max_height", maxHeight, "variant", DisplayURL(mustParse(pick)))
		in.URL = pick
	}
}

func mustParse(raw string) *url.URL {
	u, _ := url.Parse(raw)
	if u == nil {
		u = &url.URL{}
	}
	return u
}
