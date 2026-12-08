package v1

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"strconv"
	"time"

	"github.com/goravel/framework/contracts/http"

	"streamly/app/facades"
	"streamly/app/http/api"
)

type AnalyticsController struct{}

func NewAnalyticsController() *AnalyticsController { return &AnalyticsController{} }

func dateRange(ctx http.Context) (time.Time, time.Time, error) {
	to := time.Now().UTC()
	from := to.Add(-7 * 24 * time.Hour)
	if v := ctx.Request().Query("from"); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			return from, to, err
		}
		from = t
	}
	if v := ctx.Request().Query("to"); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			return from, to, err
		}
		to = t
	}
	if !to.After(from) || to.Sub(from) > 366*24*time.Hour {
		return from, to, fmt.Errorf("invalid range")
	}
	return from, to, nil
}

// Summary returns totals and series for the range. Streaming time counts
// only the part of each run's live period that falls inside the range.
func (c *AnalyticsController) Summary(ctx http.Context) http.Response {
	from, to, err := dateRange(ctx)
	if err != nil {
		return api.Fail(ctx, http.StatusBadRequest, api.CodeValidation, "from and to must be RFC 3339 times within one year.")
	}
	q := facades.Orm().Query()
	var totals struct {
		Runs           int64
		Broadcasts     int64
		Failed         int64
		Successful     int64
		StreamSeconds  float64
		AvgRunSeconds  float64
		AvgBitrateKbps float64
	}
	_ = q.Raw(`
		WITH r AS (
			SELECT broadcast_id, status, end_reason,
			       GREATEST(COALESCE(live_at, started_at), ?::timestamptz) AS s,
			       LEAST(COALESCE(ended_at, now()), ?::timestamptz) AS e,
			       live_at
			FROM broadcast_runs WHERE started_at < ? AND COALESCE(ended_at, now()) > ?)
		SELECT count(*) AS runs, count(DISTINCT broadcast_id) AS broadcasts,
		       count(*) FILTER (WHERE status = 'failed') AS failed,
		       count(*) FILTER (WHERE status <> 'failed' AND live_at IS NOT NULL) AS successful,
		       COALESCE(sum(EXTRACT(epoch FROM e - s)) FILTER (WHERE live_at IS NOT NULL AND e > s), 0) AS stream_seconds,
		       COALESCE(avg(EXTRACT(epoch FROM e - s)) FILTER (WHERE live_at IS NOT NULL AND e > s), 0) AS avg_run_seconds,
		       (SELECT COALESCE(avg(bitrate_kbps), 0) FROM broadcast_statistics WHERE bucket BETWEEN ? AND ? AND bitrate_kbps > 0) AS avg_bitrate_kbps
		FROM r`, from, to, to, from, from, to).Scan(&totals)

	type day struct {
		Day         string  `json:"day"`
		StreamHours float64 `json:"stream_hours"`
		Runs        int64   `json:"runs"`
		Failures    int64   `json:"failures"`
	}
	var days []day
	_ = q.Raw(`
		WITH d AS (SELECT generate_series(date_trunc('day', ?::timestamptz), date_trunc('day', ?::timestamptz), interval '1 day') AS day)
		SELECT to_char(d.day, 'YYYY-MM-DD') AS day,
		       COALESCE(sum(EXTRACT(epoch FROM LEAST(COALESCE(r.ended_at, now()), d.day + interval '1 day') - GREATEST(r.live_at, d.day))) FILTER (
		           WHERE r.live_at IS NOT NULL AND LEAST(COALESCE(r.ended_at, now()), d.day + interval '1 day') > GREATEST(r.live_at, d.day)), 0) / 3600 AS stream_hours,
		       count(r.id) FILTER (WHERE r.started_at >= d.day AND r.started_at < d.day + interval '1 day') AS runs,
		       count(r.id) FILTER (WHERE r.status = 'failed' AND r.started_at >= d.day AND r.started_at < d.day + interval '1 day') AS failures
		FROM d LEFT JOIN broadcast_runs r ON r.started_at < d.day + interval '1 day' AND COALESCE(r.ended_at, now()) > d.day
		GROUP BY d.day ORDER BY d.day`, from, to).Scan(&days)
	if days == nil {
		days = []day{}
	}

	type destRow struct {
		DestinationID string  `json:"destination_id"`
		Name          string  `json:"name"`
		Platform      string  `json:"platform"`
		Runs          int64   `json:"runs"`
		Failed        int64   `json:"failed"`
		Reconnects    int64   `json:"reconnects"`
		BytesSent     int64   `json:"bytes_sent"`
		Reliability   float64 `json:"reliability"` // share of runs without failure
	}
	var dests []destRow
	_ = q.Raw(`SELECT d.id AS destination_id, d.name, d.platform, count(o.id) AS runs,
			count(o.id) FILTER (WHERE o.status = 'failed') AS failed, COALESCE(sum(o.reconnect_count), 0) AS reconnects,
			COALESCE(sum(o.bytes_sent), 0) AS bytes_sent,
			CASE WHEN count(o.id) = 0 THEN 1 ELSE 1 - (count(o.id) FILTER (WHERE o.status = 'failed' OR o.reconnect_count > 0))::float / count(o.id) END AS reliability
		FROM destinations d
		JOIN broadcast_run_outputs o ON o.destination_id = d.id
		JOIN broadcast_runs r ON r.id = o.run_id AND r.started_at BETWEEN ? AND ?
		GROUP BY d.id ORDER BY runs DESC LIMIT 50`, from, to).Scan(&dests)
	if dests == nil {
		dests = []destRow{}
	}

	type hostPoint struct {
		At         string  `json:"at"`
		CPUPercent float64 `json:"cpu_percent"`
		RAMPercent float64 `json:"ram_percent"`
		NetTxMbps  float64 `json:"net_tx_mbps"`
	}
	bucket := max(300, int(to.Sub(from).Seconds())/200)
	var host []hostPoint
	_ = q.Raw(`SELECT to_char(to_timestamp(floor(extract(epoch FROM recorded_at) / ?) * ?) AT TIME ZONE 'UTC', 'YYYY-MM-DD"T"HH24:MI:SS"Z"') AS at,
			avg(cpu_percent) AS cpu_percent,
			avg(CASE WHEN ram_total_bytes > 0 THEN ram_used_bytes::float / ram_total_bytes * 100 END) AS ram_percent,
			avg(net_tx_bps) / 1e6 AS net_tx_mbps
		FROM server_heartbeats WHERE recorded_at BETWEEN ? AND ? GROUP BY 1 ORDER BY 1`, bucket, bucket, from, to).Scan(&host)
	if host == nil {
		host = []hostPoint{}
	}

	return api.Data(ctx, http.StatusOK, http.Json{
		"from": from, "to": to, "totals": totals, "days": days, "destinations": dests, "host": host,
	})
}

// ExportRuns streams the runs in the range as CSV.
func (c *AnalyticsController) ExportRuns(ctx http.Context) http.Response {
	from, to, err := dateRange(ctx)
	if err != nil {
		return api.Fail(ctx, http.StatusBadRequest, api.CodeValidation, "from and to must be RFC 3339 times within one year.")
	}
	var rows []struct {
		Broadcast string
		RunID     string
		Trigger   string
		Attempt   int
		Status    string
		StartedAt time.Time
		LiveAt    *time.Time
		EndedAt   *time.Time
		EndReason *string
		Error     *string
	}
	_ = facades.Orm().Query().Raw(`SELECT b.name AS broadcast, r.id AS run_id, r.trigger, r.attempt, r.status, r.started_at, r.live_at, r.ended_at, r.end_reason, r.error
		FROM broadcast_runs r JOIN broadcasts b ON b.id = r.broadcast_id
		WHERE r.started_at BETWEEN ? AND ? ORDER BY r.started_at`, from, to).Scan(&rows)

	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"broadcast", "run_id", "trigger", "attempt", "status", "started_at_utc", "live_at_utc", "ended_at_utc", "live_seconds", "end_reason", "error"})
	f := func(t *time.Time) string {
		if t == nil {
			return ""
		}
		return t.UTC().Format(time.RFC3339)
	}
	for _, r := range rows {
		live := ""
		if r.LiveAt != nil {
			end := time.Now()
			if r.EndedAt != nil {
				end = *r.EndedAt
			}
			live = strconv.Itoa(int(end.Sub(*r.LiveAt).Seconds()))
		}
		_ = w.Write([]string{csvSafe(r.Broadcast), r.RunID, r.Trigger, strconv.Itoa(r.Attempt), r.Status, r.StartedAt.UTC().Format(time.RFC3339),
			f(r.LiveAt), f(r.EndedAt), live, deref(r.EndReason), csvSafe(deref(r.Error))})
	}
	w.Flush()
	name := fmt.Sprintf("streamly-runs-%s-to-%s.csv", from.Format("2006-01-02"), to.Format("2006-01-02"))
	ctx.Response().Header("Content-Disposition", `attachment; filename="`+name+`"`)
	return ctx.Response().Data(http.StatusOK, "text/csv; charset=utf-8", buf.Bytes())
}

// csvSafe stops spreadsheet formula injection from user-provided names.
func csvSafe(s string) string {
	if s != "" && (s[0] == '=' || s[0] == '+' || s[0] == '-' || s[0] == '@' || s[0] == '\t' || s[0] == '\r') {
		return "'" + s
	}
	return s
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
