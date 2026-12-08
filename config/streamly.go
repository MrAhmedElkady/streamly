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
