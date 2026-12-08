package v1

import (
	"bytes"
	"crypto/subtle"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/goravel/framework/contracts/http"
	"github.com/goravel/framework/support"

	"streamly/app/facades"
	"streamly/app/http/api"
	"streamly/app/platform"
	"streamly/app/services"
	"streamly/internal/obs"
)

// MetricsController serves liveness, readiness and Prometheus metrics. None of
// these use the session: probes and scrapers are machines.
type MetricsController struct{}

func NewMetricsController() *MetricsController { return &MetricsController{} }

// Live answers as long as the process can serve HTTP. Orchestrators restart
// the process when it fails; it deliberately checks no dependencies, so a
// database outage does not cause a restart loop.
func (c *MetricsController) Live(ctx http.Context) http.Response {
	return api.Data(ctx, http.StatusOK, http.Json{"status": "ok"})
}

// Ready reports whether this instance should receive traffic: database and
// Redis reachable, FFmpeg present, and not shutting down.
func (c *MetricsController) Ready(ctx http.Context) http.Response {
	checks, ok := readiness()
	status := http.StatusOK
	if !ok {
		status = http.StatusServiceUnavailable
	}
	return api.Data(ctx, status, http.Json{"status": map[bool]string{true: "ok", false: "unavailable"}[ok], "checks": checks})
}

func readiness() (map[string]string, bool) {
	checks := map[string]string{"database": "ok", "cache": "ok", "ffmpeg": "ok", "shutdown": "no"}
	ok := true
	if _, err := facades.Orm().Query().Exec("SELECT 1"); err != nil {
		checks["database"], ok = "down", false
	}
	if err := facades.Cache().Put("health:ping", "1", 10*time.Second); err != nil {
		checks["cache"], ok = "down", false
	}
	if p := platform.Get(); p.Capabilities() == nil {
		if _, err := exec.LookPath(p.FFmpegPath); err != nil {
			checks["ffmpeg"], ok = "missing", false
		} else {
			checks["ffmpeg"] = "not detected yet"
		}
	}
	if obs.Draining() {
		checks["shutdown"], ok = "draining", false
	}
	return checks, ok
}

// Metrics serves the Prometheus text format. It is disabled (404) unless
// STREAMLY_METRICS_TOKEN is set, and the scraper must send it as a bearer
// token. Labels are limited to IDs of active runs and fixed enums, so
// cardinality stays bounded.
func (c *MetricsController) Metrics(ctx http.Context) http.Response {
	token := facades.Config().GetString("streamly.metrics_token")
	if token == "" {
		return api.Fail(ctx, http.StatusNotFound, api.CodeNotFound, "Not found.")
	}
	got := strings.TrimPrefix(ctx.Request().Header("Authorization"), "Bearer ")
	if subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
		return api.Fail(ctx, http.StatusUnauthorized, api.CodeUnauthorized, "A valid metrics token is required.")
	}

	var buf bytes.Buffer
	m := obs.NewWriter(&buf)
	p := platform.Get()

	m.Gauge("streamly_build_info", "Build information.", 1, obs.Labels{"goravel": support.Version, "go": runtime.Version()})
	m.Gauge("streamly_process_start_time_seconds", "Unix time the process started.", float64(obs.StartedAt().Unix()), nil)
	checks, ready := readiness()
	m.Gauge("streamly_ready", "1 when this instance should receive traffic.", b2f(ready), nil)
	for _, dep := range []string{"database", "cache"} {
		m.Gauge("streamly_dependency_up", "1 when the dependency answers.", b2f(checks[dep] == "ok"), obs.Labels{"dependency": dep})
	}

	// Local engine: runs on this node.
	live := 0
	outputs := map[string]int{}
	var direct []string // runs writing straight to their only destination
	if e := p.Engine(); e != nil {
		for _, s := range e.Active() {
			if s.Exited {
				continue
			}
			l := obs.Labels{"broadcast_id": s.BroadcastID}
			if s.LiveAt != nil {
				live++
			}
			m.Gauge("streamly_run_fps", "Encoder frames per second.", s.Progress.FPS, l)
			m.Gauge("streamly_run_bitrate_kbps", "Encoder output bitrate.", s.Progress.BitrateKbps, l)
			m.Gauge("streamly_run_speed", "Encoding speed relative to real time (1 = real time).", s.Progress.Speed, l)
			m.Counter("streamly_run_dropped_frames_total", "Frames dropped by the encoder.", float64(s.Progress.DropFrames), l)
			if len(s.Outputs) == 0 {
				direct = append(direct, s.RunID)
			}
			for _, o := range s.Outputs {
				outputs[string(o.Status)]++
				ol := obs.Labels{"broadcast_id": s.BroadcastID, "destination_id": o.DestinationID}
				m.Counter("streamly_output_bytes_sent_total", "Bytes delivered to the destination.", float64(o.BytesSent), ol)
				m.Counter("streamly_output_reconnects_total", "Reconnects to the destination in this run.", float64(o.Reconnects), ol)
			}
		}
	}
	// Single-destination runs have no pusher; their output row in the
	// database carries the same information.
	if len(direct) > 0 {
		var rows []struct {
			BroadcastID    string
			DestinationID  string
			Status         string
			BytesSent      int64
			ReconnectCount int64
		}
		_ = facades.Orm().Query().Raw(`SELECT r.broadcast_id, o.destination_id, o.status, o.bytes_sent, o.reconnect_count
			FROM broadcast_run_outputs o JOIN broadcast_runs r ON r.id = o.run_id WHERE o.run_id IN ?`, direct).Scan(&rows)
		for _, o := range rows {
			outputs[o.Status]++
			ol := obs.Labels{"broadcast_id": o.BroadcastID, "destination_id": o.DestinationID}
			m.Counter("streamly_output_bytes_sent_total", "Bytes delivered to the destination.", float64(o.BytesSent), ol)
			m.Counter("streamly_output_reconnects_total", "Reconnects to the destination in this run.", float64(o.ReconnectCount), ol)
		}
	}
	m.Gauge("streamly_runs_live", "Runs on this node that are live.", float64(live), nil)
	for status, n := range outputs {
		m.Gauge("streamly_outputs", "Destination outputs on this node by status.", float64(n), obs.Labels{"status": status})
	}

	// Cluster-wide state from the database.
	var byStatus []struct {
		Status string
		N      int64
	}
	_ = facades.Orm().Query().Raw(`SELECT status, count(*) AS n FROM broadcasts WHERE deleted_at IS NULL GROUP BY status`).Scan(&byStatus)
	for _, r := range byStatus {
		m.Gauge("streamly_broadcasts", "Broadcasts by status.", float64(r.N), obs.Labels{"status": r.Status})
	}
	var servers []struct {
		Status string
		N      int64
	}
	_ = facades.Orm().Query().Raw(`SELECT status, count(*) AS n FROM streaming_servers WHERE deleted_at IS NULL GROUP BY status`).Scan(&servers)
	for _, r := range servers {
		m.Gauge("streamly_servers", "Servers by status.", float64(r.N), obs.Labels{"status": r.Status})
	}
	m.Gauge("streamly_agents_connected", "Remote agents connected to this control plane.", float64(services.Nodes().ConnectedCount()), nil)
	m.Gauge("streamly_realtime_clients", "WebSocket clients connected to this instance.", float64(p.Hub.ClientCount()), nil)

	for name, j := range obs.Jobs() {
		l := obs.Labels{"job": name}
		m.Counter("streamly_job_runs_total", "Background job iterations.", float64(j.Runs), l)
		m.Counter("streamly_job_failures_total", "Background job iterations that panicked.", float64(j.Failures), l)
		m.Gauge("streamly_job_last_duration_seconds", "Duration of the latest iteration.", j.LastRun.Seconds(), l)
		if !j.LastSuccess.IsZero() {
			m.Gauge("streamly_job_last_success_time_seconds", "Unix time of the latest successful iteration.", float64(j.LastSuccess.Unix()), l)
		}
	}

	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	m.Gauge("streamly_go_goroutines", "Goroutines.", float64(runtime.NumGoroutine()), nil)
	m.Gauge("streamly_go_heap_bytes", "Heap in use.", float64(ms.HeapInuse), nil)

	_ = m.Flush()
	ctx.Response().Header("Cache-Control", "no-store")
	return ctx.Response().Data(http.StatusOK, "text/plain; version=0.0.4; charset=utf-8", buf.Bytes())
}

func b2f(b bool) float64 {
	if b {
		return 1
	}
	return 0
}
