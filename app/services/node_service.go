package services

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"runtime"
	"strconv"
	"strings"

	"github.com/goravel/framework/support/carbon"

	"streamly/app/facades"
	"streamly/app/models"
	"streamly/app/platform"
	"streamly/internal/monitoring"
)

// EnsureLocalServer creates or refreshes the row for this machine and stores
// the detected FFmpeg capabilities.
func EnsureLocalServer(ctx context.Context) (*models.StreamingServer, error) {
	p := platform.Get()
	hostname, _ := os.Hostname()
	caps, capErr := p.DetectCapabilities(ctx)
	capsMap := map[string]any{}
	version := ""
	if capErr == nil {
		b, _ := json.Marshal(caps)
		_ = json.Unmarshal(b, &capsMap)
		version = caps.Version
	} else {
		capsMap["error"] = capErr.Error()
		p.Logger.Error("ffmpeg detection failed", "error", capErr)
	}
	capsJSON, _ := json.Marshal(capsMap)

	name := facades.Config().GetString("streamly.node_name", "local")
	var id string
	err := facades.Orm().Query().Raw(`
		INSERT INTO streaming_servers (id, name, kind, hostname, os, arch, go_version, ffmpeg_version, cpu_model, cpu_cores,
		                               ram_total_bytes, capabilities, status, max_concurrent_runs, last_heartbeat_at)
		VALUES (?, ?, 'local', ?, ?, ?, ?, ?, ?, ?, ?, ?::jsonb, 'online', ?, now())
		ON CONFLICT (kind) WHERE kind = 'local' AND deleted_at IS NULL DO UPDATE SET
		  name = EXCLUDED.name, hostname = EXCLUDED.hostname, os = EXCLUDED.os, arch = EXCLUDED.arch,
		  go_version = EXCLUDED.go_version, ffmpeg_version = EXCLUDED.ffmpeg_version, cpu_model = EXCLUDED.cpu_model,
		  cpu_cores = EXCLUDED.cpu_cores, ram_total_bytes = EXCLUDED.ram_total_bytes, capabilities = EXCLUDED.capabilities,
		  status = 'online', max_concurrent_runs = EXCLUDED.max_concurrent_runs, last_heartbeat_at = now(), updated_at = now()
		RETURNING id`,
		models.NewID(), name, hostname, runtime.GOOS, runtime.GOARCH, runtime.Version(), version, cpuModel(), runtime.NumCPU(),
		memTotal(), string(capsJSON), p.MaxRuns,
	).Scan(&id)
	if err != nil {
		return nil, err
	}
	p.SetLocalServerID(id)
	var server models.StreamingServer
	_ = facades.Orm().Query().Where("id", id).First(&server)
	return &server, nil
}

var collector *monitoring.Collector

// Heartbeat samples host metrics, records them, and publishes them live.
func Heartbeat() *monitoring.Metrics {
	p := platform.Get()
	if p.LocalServerID() == "" {
		return nil
	}
	if collector == nil {
		collector = monitoring.NewCollector(p.MediaRoot)
	}
	m := collector.Sample()
	RecordHeartbeat(p.LocalServerID(), m, len(p.Engine().Active()))
	return &m
}

// RecordHeartbeat stores a sample for any server (local or remote agent).
func RecordHeartbeat(serverID string, m monitoring.Metrics, activeRuns int) {
	q := facades.Orm().Query()
	_, _ = q.Model(&models.StreamingServer{}).Where("id", serverID).
		Update(map[string]any{"last_heartbeat_at": carbon.NewDateTime(carbon.Now()), "status": "online"})
	_, _ = q.Exec(`INSERT INTO server_heartbeats (server_id, recorded_at, cpu_percent, ram_used_bytes, ram_total_bytes, disk_used_bytes,
		disk_total_bytes, net_rx_bps, net_tx_bps, load_1, active_runs) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		serverID, m.At, m.CPUPercent, m.RAMUsedBytes, m.RAMTotalBytes, m.DiskUsed, m.DiskTotal, m.NetRxBps, m.NetTxBps, m.Load1, activeRuns)
	platform.Get().Hub.Publish("overview", "server.metrics", map[string]any{"server_id": serverID, "metrics": m, "active_runs": activeRuns}, true)
	Notify().CheckHostThresholds(serverID, m)
}

// PruneHeartbeats keeps 7 days of samples.
func PruneHeartbeats() {
	_, _ = facades.Orm().Query().Exec(`DELETE FROM server_heartbeats WHERE recorded_at < now() - interval '7 days'`)
}

func MarkLocalServerOffline() {
	p := platform.Get()
	if p.LocalServerID() == "" {
		return
	}
	_, _ = facades.Orm().Query().Model(&models.StreamingServer{}).Where("id", p.LocalServerID()).Update("status", "offline")
}

func cpuModel() string {
	f, err := os.Open("/proc/cpuinfo")
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if k, v, ok := strings.Cut(sc.Text(), ":"); ok && strings.TrimSpace(k) == "model name" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func memTotal() int64 {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) >= 2 && fields[0] == "MemTotal:" {
			kb, _ := strconv.ParseInt(fields[1], 10, 64)
			return kb * 1024
		}
	}
	return 0
}
