package config

import (
	"strings"

	"github.com/goravel/framework/support/path"
	"github.com/spf13/cast"

	"streamly/app/facades"
)

func init() {
	config := facades.Config()
	config.Add("streamly", map[string]any{
		// FFmpeg binaries (names are resolved through PATH).
		"ffmpeg_path":  config.Env("STREAMLY_FFMPEG_PATH", "ffmpeg"),
		"ffprobe_path": config.Env("STREAMLY_FFPROBE_PATH", "ffprobe"),

		// Updates from the panel: the GitHub repository releases come from, a
		// token with read access when it is private, and the directory the
		// install.sh-managed updater watches (see Settings → Updates).
		"update_repo":  config.Env("STREAMLY_REPO", "MrAhmedElkady/streamly"),
		"github_token": config.Env("STREAMLY_GITHUB_TOKEN", ""),
		"update_dir":   config.Env("STREAMLY_UPDATE_DIR", "/var/lib/streamly/update"),
		// "docker" in the official image: the panel then explains how to pull.
		"runtime": config.Env("STREAMLY_RUNTIME", ""),

		// Name of this machine in the Servers list.
		"node_name": config.Env("STREAMLY_NODE_NAME", "local"),

		// Private addresses user-supplied URLs may reach anyway (CIDRs or IPs,
		// comma separated). Everything private is blocked by default; allow a
		// local RTMP test server with e.g. "127.0.0.1".
		"egress_allow": splitList(cast.ToString(config.Env("STREAMLY_EGRESS_ALLOW", ""))),

		// File sources must live under this directory.
		"media_root": config.Env("STREAMLY_MEDIA_ROOT", path.Storage("app/media")),

		// Per-run FFmpeg logs (downloadable from the broadcast page).
		"run_log_dir": config.Env("STREAMLY_RUN_LOG_DIR", path.Storage("logs/runs")),

		// Seconds FFmpeg gets to finish cleanly after SIGINT before SIGKILL.
		"stop_grace_seconds": config.Env("STREAMLY_STOP_GRACE_SECONDS", 10),

		// Maximum concurrent runs on this node.
		"max_concurrent_runs": config.Env("STREAMLY_MAX_CONCURRENT_RUNS", 10),
		// Requests per minute per client IP across the API (login has its own, stricter limit).
		"api_rate_per_minute": config.Env("STREAMLY_API_RATE_PER_MINUTE", 600),

		// Reverse proxies whose X-Forwarded-For is believed (IPs or CIDRs, comma
		// separated). Empty: the socket address is the client, headers ignored.
		"trusted_proxies": splitList(cast.ToString(config.Env("STREAMLY_TRUSTED_PROXIES", ""))),

		// Bearer token for GET /metrics (Prometheus). Empty disables the endpoint.
		"metrics_token": config.Env("STREAMLY_METRICS_TOKEN", ""),
	})
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
