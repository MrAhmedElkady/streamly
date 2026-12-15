package v1

import (
	"strconv"
	"time"

	"github.com/goravel/framework/contracts/http"
	"golang.org/x/mod/semver"

	"streamly/app/facades"
	"streamly/app/http/api"
	"streamly/app/models"
	"streamly/app/services"
	"streamly/internal/buildinfo"
)

type OperationsController struct{}

func NewOperationsController() *OperationsController { return &OperationsController{} }

// ---- servers

type serverRow struct {
	models.StreamingServer
	CPUPercent *float64 `json:"cpu_percent"`
	RAMUsed    *int64   `json:"ram_used_bytes"`
	DiskUsed   *int64   `json:"disk_used_bytes"`
	DiskTotal  *int64   `json:"disk_total_bytes_now"`
	NetRx      *int64   `json:"net_rx_bps"`
	NetTx      *int64   `json:"net_tx_bps"`
	Load1      *float64 `json:"load_1"`
	ActiveRuns int64    `json:"active_runs"`
	Broadcasts int64    `json:"assigned_broadcasts"`
}

func (c *OperationsController) Servers(ctx http.Context) http.Response {
	var servers []models.StreamingServer
	if err := facades.Orm().Query().Order("kind").Order("name").Find(&servers); err != nil {
		return fail(ctx, err)
	}
	out := make([]map[string]any, 0, len(servers))
	for _, s := range servers {
		var hb struct {
			CPUPercent     float64
			RAMUsedBytes   int64
			DiskUsedBytes  int64
			DiskTotalBytes int64
			NetRxBps       int64
			NetTxBps       int64
			Load1          float64
			RecordedAt     *time.Time
		}
		_ = facades.Orm().Query().Raw(`SELECT cpu_percent, ram_used_bytes, disk_used_bytes, disk_total_bytes, net_rx_bps, net_tx_bps, load_1, recorded_at
			FROM server_heartbeats WHERE server_id = ? ORDER BY recorded_at DESC LIMIT 1`, s.ID).Scan(&hb)
		var active int64
		_ = facades.Orm().Query().Raw(`SELECT count(*) FROM broadcast_runs WHERE server_id = ? AND status IN ('starting','live','reconnecting','stopping')`, s.ID).Scan(&active)
		row := map[string]any{
			"id": s.ID, "name": s.Name, "kind": s.Kind, "hostname": s.Hostname, "ip_address": s.IPAddress, "os": s.OS, "arch": s.Arch,
			"go_version": s.GoVersion, "ffmpeg_version": s.FFmpegVersion, "cpu_model": s.CPUModel, "cpu_cores": s.CPUCores,
			"ram_total_bytes": s.RAMTotalBytes, "status": s.Status, "max_concurrent_runs": s.MaxConcurrentRuns,
			"last_heartbeat_at": s.LastHeartbeatAt, "capabilities": s.Capabilities, "active_runs": active, "labels": s.Labels,
			"agent_version": s.AgentVersion, "update_to": nil, "description": s.Description,
		}
		// The broadcasts assigned to it (no server = this one), so it is
		// clear which channels each machine carries.
		type assigned struct {
			ID          string `json:"id"`
			Name        string `json:"name"`
			Description string `json:"description"`
			Status      string `json:"status"`
		}
		bl := []assigned{}
		_ = facades.Orm().Query().Raw(`SELECT id, name, description, status FROM broadcasts WHERE deleted_at IS NULL
			AND (server_id = ? OR (? AND (server_id IS NULL OR server_id = ''))) ORDER BY name`, s.ID, s.Kind == "local").Scan(&bl)
		row["broadcasts"] = bl
		if s.Kind == "local" {
			row["agent_version"] = buildinfo.Version
		} else if semver.IsValid(buildinfo.Version) && s.AgentVersion != buildinfo.Version {
			row["update_to"] = buildinfo.Version
		}
		if hb.RecordedAt != nil {
			row["metrics"] = map[string]any{"cpu_percent": hb.CPUPercent, "ram_used_bytes": hb.RAMUsedBytes, "disk_used_bytes": hb.DiskUsedBytes,
				"disk_total_bytes": hb.DiskTotalBytes, "net_rx_bps": hb.NetRxBps, "net_tx_bps": hb.NetTxBps, "load_1": hb.Load1, "at": hb.RecordedAt}
		}
		out = append(out, row)
	}
	return api.List(ctx, out, nil)
}

func (c *OperationsController) ServerMetrics(ctx http.Context) http.Response {
	minutes, _ := strconv.Atoi(ctx.Request().Query("minutes", "60"))
	if minutes <= 0 || minutes > 7*24*60 {
		minutes = 60
	}
	// Downsample to at most ~360 points.
	bucket := max(5, minutes*60/360)
	type point struct {
		At         string  `json:"at"`
		CPUPercent float64 `json:"cpu_percent"`
		RAMPercent float64 `json:"ram_percent"`
		NetRxBps   float64 `json:"net_rx_bps"`
		NetTxBps   float64 `json:"net_tx_bps"`
		ActiveRuns float64 `json:"active_runs"`
	}
	var rows []point
	err := facades.Orm().Query().Raw(`SELECT strftime('%Y-%m-%dT%H:%M:%SZ', (unixepoch(recorded_at) / ?) * ?, 'unixepoch') AS at,
			avg(cpu_percent) AS cpu_percent, avg(CASE WHEN ram_total_bytes > 0 THEN CAST(ram_used_bytes AS real) / ram_total_bytes * 100 END) AS ram_percent,
			avg(net_rx_bps) AS net_rx_bps, avg(net_tx_bps) AS net_tx_bps, avg(active_runs) AS active_runs
		FROM server_heartbeats WHERE server_id = ? AND recorded_at > ago(? * 60)
		GROUP BY 1 ORDER BY 1`, bucket, bucket, ctx.Request().Route("id"), minutes).Scan(&rows)
	if err != nil {
		return fail(ctx, err)
	}
	if rows == nil {
		rows = []point{}
	}
	return api.List(ctx, rows, map[string]any{"bucket_seconds": bucket})
}

// ---- recent events (overview)

func (c *OperationsController) RecentEvents(ctx http.Context) http.Response {
	var rows []struct {
		models.BroadcastEvent
		BroadcastName string `json:"broadcast_name"`
	}
	cond, args := account(ctx).SQL("b.owner_id")
	err := facades.Orm().Query().Raw(`SELECT e.*, b.name AS broadcast_name FROM broadcast_events e
		JOIN broadcasts b ON b.id = e.broadcast_id WHERE 1 = 1`+cond+` ORDER BY e.id DESC LIMIT 25`, args...).Scan(&rows)
	if err != nil {
		return fail(ctx, err)
	}
	out := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		out = append(out, map[string]any{"id": r.ID, "broadcast_id": r.BroadcastID, "broadcast_name": r.BroadcastName, "type": r.Type,
			"to_status": r.ToStatus, "data": r.Data, "created_at": r.CreatedAt})
	}
	return api.List(ctx, out, nil)
}

// ---- schedules

func (c *OperationsController) Schedules(ctx http.Context) http.Response {
	var list []models.BroadcastSchedule
	q := facades.Orm().Query().Order("next_run_at")
	if acc := account(ctx); !acc.All {
		q = q.Where("broadcast_id IN (SELECT id FROM broadcasts WHERE owner_id = ?)", acc.Tenant())
	}
	if b := ctx.Request().Query("broadcast_id"); b != "" {
		q = q.Where("broadcast_id", b)
	}
	if err := q.Find(&list); err != nil {
		return fail(ctx, err)
	}
	out := make([]map[string]any, 0, len(list))
	for i := range list {
		out = append(out, services.ScheduleResource(&list[i]))
	}
	return api.List(ctx, out, nil)
}

func (c *OperationsController) Calendar(ctx http.Context) http.Response {
	from, err1 := time.Parse(time.RFC3339, ctx.Request().Query("from"))
	to, err2 := time.Parse(time.RFC3339, ctx.Request().Query("to"))
	if err1 != nil || err2 != nil || !to.After(from) {
		return api.Fail(ctx, http.StatusBadRequest, api.CodeValidation, "from and to must be RFC 3339 times with from < to.")
	}
	occ, err := services.Schedules().Occurrences(account(ctx), from, to)
	if err != nil {
		return fail(ctx, err)
	}
	return api.List(ctx, occ, nil)
}

func (c *OperationsController) SaveSchedule(ctx http.Context) http.Response {
	var in services.ScheduleInput
	if res, ok := bind(ctx, &in); !ok {
		return res
	}
	if err := account(ctx).CheckField("broadcast_id", "broadcasts", in.BroadcastID); err != nil {
		return fail(ctx, err)
	}
	sc, err := services.Schedules().Save(ctx.Request().Route("id"), in, userID(ctx))
	if err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusOK, services.ScheduleResource(sc))
}

func (c *OperationsController) DeleteSchedule(ctx http.Context) http.Response {
	if err := services.Schedules().Delete(ctx.Request().Route("id")); err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusOK, http.Json{"deleted": true})
}

// ---- notifications (inbox)

func (c *OperationsController) Notifications(ctx http.Context) http.Response {
	var rows []struct {
		models.Notification
		Read bool `json:"read"`
	}
	cond, args := account(ctx).SQL("n.owner_id")
	err := facades.Orm().Query().Raw(`SELECT n.*, (r.user_id IS NOT NULL) AS read FROM notifications n
		LEFT JOIN notification_reads r ON r.notification_id = n.id AND r.user_id = ?
		WHERE 1 = 1`+cond+` ORDER BY n.created_at DESC LIMIT 50`, append([]any{userID(ctx)}, args...)...).Scan(&rows)
	if err != nil {
		return fail(ctx, err)
	}
	var unread int64
	_ = facades.Orm().Query().Raw(`SELECT count(*) FROM notifications n WHERE n.created_at > ago(30 * 86400)
		AND NOT EXISTS (SELECT 1 FROM notification_reads r WHERE r.notification_id = n.id AND r.user_id = ?)`+cond,
		append([]any{userID(ctx)}, args...)...).Scan(&unread)
	out := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		out = append(out, map[string]any{"id": r.ID, "type": r.Type, "severity": r.Severity, "title": r.Title, "body": r.Body,
			"link": r.Link, "created_at": r.CreatedAt, "read": r.Read})
	}
	return api.List(ctx, out, map[string]any{"unread": unread})
}

func (c *OperationsController) MarkRead(ctx http.Context) http.Response {
	id := ctx.Request().Route("id")
	if id == "all" {
		cond, args := account(ctx).SQL("owner_id")
		_, _ = facades.Orm().Query().Exec(`INSERT INTO notification_reads (notification_id, user_id)
			SELECT id, ? FROM notifications WHERE 1 = 1`+cond+` ON CONFLICT DO NOTHING`, append([]any{userID(ctx)}, args...)...)
	} else {
		_, _ = facades.Orm().Query().Exec(`INSERT INTO notification_reads (notification_id, user_id) VALUES (?, ?) ON CONFLICT DO NOTHING`, id, userID(ctx))
	}
	return api.Data(ctx, http.StatusOK, http.Json{"read": true})
}

// ---- notification channels

// ownChannel answers 404 unless the channel is the signed-in user's: alert
// channels are personal, even for staff.
func ownChannel(ctx http.Context) (string, bool) {
	id := ctx.Request().Route("id")
	var n int64
	_ = facades.Orm().Query().Raw(`SELECT count(*) FROM notification_channels WHERE id = ? AND owner_id = ?`, id, userID(ctx)).Scan(&n)
	return id, n > 0
}

func (c *OperationsController) Channels(ctx http.Context) http.Response {
	var list []models.NotificationChannel
	if err := facades.Orm().Query().Where("owner_id", userID(ctx)).Order("created_at").Find(&list); err != nil {
		return fail(ctx, err)
	}
	out := make([]map[string]any, 0, len(list))
	for i := range list {
		out = append(out, services.ChannelResource(&list[i]))
	}
	staff := account(ctx).All
	events := make([]map[string]any, 0, len(services.NotificationEvents))
	for _, e := range services.NotificationEvents {
		if e.Staff && !staff {
			continue
		}
		events = append(events, map[string]any{"type": e.Type, "label": e.Label, "severity": e.Severity, "staff": e.Staff})
	}
	return api.List(ctx, out, map[string]any{"events": events, "staff": staff,
		"mail_configured": facades.Config().GetString("mail.host") != "", "telegram_bot": services.SystemBotConfigured()})
}

func (c *OperationsController) SaveChannel(ctx http.Context) http.Response {
	var in services.ChannelInput
	if res, ok := bind(ctx, &in); !ok {
		return res
	}
	id := ctx.Request().Route("id")
	if id != "" {
		if _, ok := ownChannel(ctx); !ok {
			return fail(ctx, services.ErrNotFound)
		}
	}
	ch, err := services.Notify().SaveChannel(account(ctx), id, in)
	if err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusOK, services.ChannelResource(ch))
}

func (c *OperationsController) DeleteChannel(ctx http.Context) http.Response {
	id, ok := ownChannel(ctx)
	if !ok {
		return fail(ctx, services.ErrNotFound)
	}
	if _, err := facades.Orm().Query().Exec(`DELETE FROM notification_channels WHERE id = ?`, id); err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusOK, http.Json{"deleted": true})
}

func (c *OperationsController) TestChannel(ctx http.Context) http.Response {
	id, ok := ownChannel(ctx)
	if !ok {
		return fail(ctx, services.ErrNotFound)
	}
	if err := services.Notify().TestChannel(id); err != nil {
		return api.Data(ctx, http.StatusOK, http.Json{"ok": false, "message": err.Error()})
	}
	return api.Data(ctx, http.StatusOK, http.Json{"ok": true, "message": "Test notification sent."})
}
