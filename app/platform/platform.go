// Package platform holds Streamly's process-wide singletons: the egress
// policy and proxy, the realtime hub, the FFmpeg engine and the detected
// capabilities. They are created once on first use; background loops start
// only in the server runner (see app/providers/engine_runner.go).
package platform

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/spf13/cast"

	"streamly/app/facades"
	"streamly/internal/broadcast"
	"streamly/internal/ffmpeg"
	"streamly/internal/realtime"
	"streamly/internal/security"
)

type Platform struct {
	Policy *security.Policy
	Redis  *redis.Client
	Hub    *realtime.Hub
	Logger *slog.Logger

	FFmpegPath  string
	FFprobePath string
	MediaRoot   string
	RunLogDir   string
	StopGrace   time.Duration
	MaxRuns     int

	proxyOnce sync.Once
	proxy     *security.EgressProxy
	proxyErr  error

	engineMu sync.Mutex
	engine   *broadcast.Engine

	capsMu sync.RWMutex
	caps   *ffmpeg.Capabilities

	localServerID string
}

var (
	once     sync.Once
	instance *Platform
	initErr  error
)

// Get returns the platform, building it on first call.
func Get() *Platform {
	once.Do(func() { instance, initErr = build() })
	if initErr != nil {
		panic(fmt.Errorf("streamly platform: %w", initErr))
	}
	return instance
}

func build() (*Platform, error) {
	cfg := facades.Config()
	policy, err := security.NewPolicy(cast.ToStringSlice(cfg.Get("streamly.egress_allow", []string{})))
	if err != nil {
		return nil, err
	}
	logger := slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo})).With("component", "streamly")

	// Short timeouts: this client carries realtime fan-out and the health
	// probe, both of which should fail fast rather than queue up.
	rdb := redis.NewClient(&redis.Options{
		Addr:         fmt.Sprintf("%s:%d", cfg.GetString("database.redis.default.host", "127.0.0.1"), cfg.GetInt("database.redis.default.port", 6379)),
		Password:     cfg.GetString("database.redis.default.password", ""),
		DB:           cfg.GetInt("database.redis.default.database", 0),
		DialTimeout:  time.Second,
		ReadTimeout:  2 * time.Second,
		WriteTimeout: 2 * time.Second,
		MaxRetries:   1,
	})

	return &Platform{
		Policy:      policy,
		Redis:       rdb,
		Hub:         realtime.NewHub(realtime.NewRedisBroker(rdb), logger),
		Logger:      logger,
		FFmpegPath:  cfg.GetString("streamly.ffmpeg_path", "ffmpeg"),
		FFprobePath: cfg.GetString("streamly.ffprobe_path", "ffprobe"),
		MediaRoot:   cfg.GetString("streamly.media_root"),
		RunLogDir:   cfg.GetString("streamly.run_log_dir"),
		StopGrace:   time.Duration(cfg.GetInt("streamly.stop_grace_seconds", 10)) * time.Second,
		MaxRuns:     cfg.GetInt("streamly.max_concurrent_runs", 10),
	}, nil
}

// Proxy starts the egress proxy on first use.
func (p *Platform) Proxy() (*security.EgressProxy, error) {
	p.proxyOnce.Do(func() { p.proxy, p.proxyErr = security.StartEgressProxy(p.Policy, p.Logger) })
	return p.proxy, p.proxyErr
}

// FFmpegEnv is the environment every FFmpeg/FFprobe process gets: the
// current environment with HTTP(S) forced through the egress proxy.
func (p *Platform) FFmpegEnv() ([]string, error) {
	proxy, err := p.Proxy()
	if err != nil {
		return nil, err
	}
	return proxy.Env(os.Environ()), nil
}

// SetEngine is called once by the broadcast service when it builds the engine.
func (p *Platform) SetEngine(e *broadcast.Engine) {
	p.engineMu.Lock()
	p.engine = e
	p.engineMu.Unlock()
}

func (p *Platform) Engine() *broadcast.Engine {
	p.engineMu.Lock()
	defer p.engineMu.Unlock()
	return p.engine
}

func (p *Platform) SetCapabilities(c *ffmpeg.Capabilities) {
	p.capsMu.Lock()
	p.caps = c
	p.capsMu.Unlock()
}

func (p *Platform) Capabilities() *ffmpeg.Capabilities {
	p.capsMu.RLock()
	defer p.capsMu.RUnlock()
	return p.caps
}

// DetectCapabilities runs (or re-runs) FFmpeg detection.
func (p *Platform) DetectCapabilities(ctx context.Context) (*ffmpeg.Capabilities, error) {
	caps, err := ffmpeg.Detect(ctx, ffmpeg.ExecRunner{}, p.FFmpegPath, p.FFprobePath)
	if err != nil {
		return nil, err
	}
	p.SetCapabilities(caps)
	return caps, nil
}

func (p *Platform) SetLocalServerID(id string) { p.localServerID = id }
func (p *Platform) LocalServerID() string      { return p.localServerID }
