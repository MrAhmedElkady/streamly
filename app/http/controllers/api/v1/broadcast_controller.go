package v1

import (
	"os"
	"path/filepath"
	"strconv"

	"github.com/goravel/framework/contracts/http"

	"streamly/app/facades"
	"streamly/app/http/api"
	"streamly/app/models"
	"streamly/app/platform"
	"streamly/app/services"
	"streamly/internal/broadcast"
	"streamly/internal/ffmpeg"
)

type BroadcastController struct{ svc *services.BroadcastService }

func NewBroadcastController() *BroadcastController {
	return &BroadcastController{svc: services.Broadcasts()}
}

type activeRun struct {
	Outputs []runOutput      `json:"outputs"`
	ID      string           `json:"id"`
	Status  string           `json:"status"`
	Attempt int              `json:"attempt"`
	Started any              `json:"started_at"`
	LiveAt  any              `json:"live_at"`
	Live    *liveRunSnapshot `json:"live,omitempty"`
}

type runOutput struct {
	DestinationID  string `json:"destination_id"`
	Status         string `json:"status"`
	BytesSent      int64  `json:"bytes_sent"`
	ReconnectCount int    `json:"reconnect_count"`
	ConnectedAt    any    `json:"connected_at"`
	LastError      any    `json:"last_error"`
	LastErrorAt    any    `json:"last_error_at"`
}

type liveRunSnapshot struct {
	PID      int `json:"pid"`
	Progress any `json:"progress"`
}

func (c *BroadcastController) currentRun(broadcastID string) *activeRun {
	var run models.BroadcastRun
	err := facades.Orm().Query().Where("broadcast_id", broadcastID).
		Where("status IN ?", []string{"starting", "live", "reconnecting", "stopping"}).First(&run)
	if err != nil || run.ID == "" {
		return nil
	}
	out := &activeRun{ID: run.ID, Status: run.Status, Attempt: run.Attempt, Started: run.StartedAt, LiveAt: run.LiveAt}
	var outputs []models.BroadcastRunOutput
	_ = facades.Orm().Query().Where("run_id", run.ID).Find(&outputs)
	var snap broadcast.Snapshot
	live := false
	if runner, err := services.RunnerFor(derefStr(run.ServerID)); err == nil {
		snap, live = runner.Snapshot(run.ID)
	}
	live = live && !snap.Exited
	out.Outputs = make([]runOutput, 0, len(outputs))
	for _, o := range outputs {
		ro := runOutput{DestinationID: o.DestinationID, Status: o.Status, BytesSent: o.BytesSent, ReconnectCount: o.ReconnectCount,
			ConnectedAt: o.ConnectedAt, LastError: o.LastError, LastErrorAt: o.LastErrorAt}
		if live {
			if u, ok := snap.Outputs[o.DestinationID]; ok && u.BytesSent > ro.BytesSent {
				ro.BytesSent = u.BytesSent
			}
		}
		out.Outputs = append(out.Outputs, ro)
	}
	if live {
		out.Live = &liveRunSnapshot{PID: snap.PID, Progress: snap.Progress}
	}
	return out
}

func (c *BroadcastController) resource(b *models.Broadcast, detailed bool) map[string]any {
	res := map[string]any{
		"id": b.ID, "name": b.Name, "description": b.Description, "status": b.Status,
		"encoding_profile_id": b.EncodingProfileID, "output_strategy": b.OutputStrategy,
		"recovery_policy": b.RecoveryPolicy, "created_at": b.CreatedAt, "updated_at": b.UpdatedAt,
		"overlay_template_id": b.OverlayTemplateID, "server_id": b.ServerID,
		"current_run": c.currentRun(b.ID),
	}
	if b.EncodingProfile != nil {
		res["encoding_profile"] = map[string]any{"id": b.EncodingProfile.ID, "name": b.EncodingProfile.Name}
	}
	sources := []map[string]any{}
	for _, bs := range b.Sources {
		if bs.Source == nil {
			continue
		}
		entry := map[string]any{"role": bs.Role, "priority": bs.Priority, "source_id": bs.SourceID}
		if detailed {
			entry["source"] = services.SourceResource(bs.Source)
		} else {
			entry["source"] = map[string]any{"id": bs.Source.ID, "name": bs.Source.Name, "type": bs.Source.Type}
		}
		sources = append(sources, entry)
	}
	dests := []map[string]any{}
	for _, bd := range b.Destinations {
		if bd.Destination == nil {
			continue
		}
		entry := map[string]any{"enabled": bd.Enabled, "destination_id": bd.DestinationID, "encoding_profile_id": bd.EncodingProfileID}
		if detailed {
			entry["destination"] = services.DestinationResource(bd.Destination)
		} else {
			entry["destination"] = map[string]any{"id": bd.Destination.ID, "name": bd.Destination.Name, "platform": bd.Destination.Platform}
		}
		dests = append(dests, entry)
	}
	res["sources"], res["destinations"] = sources, dests
	return res
}

func (c *BroadcastController) Index(ctx http.Context) http.Response {
	var list []models.Broadcast
	q := account(ctx).Scope(facades.Orm().Query(), "owner_id").With("EncodingProfile").With("Sources.Source").With("Destinations.Destination").
		Where("is_template", false).Order("created_at desc")
	if status := ctx.Request().Query("status"); status != "" {
		q = q.Where("status", status)
	}
	if search := ctx.Request().Query("search"); search != "" {
		q = q.Where("name LIKE ?", "%"+search+"%")
	}
	if err := q.Limit(500).Find(&list); err != nil {
		return fail(ctx, err)
	}
	out := make([]map[string]any, 0, len(list))
	for i := range list {
		out = append(out, c.resource(&list[i], false))
	}
	return api.List(ctx, out, nil)
}

func (c *BroadcastController) Show(ctx http.Context) http.Response {
	b, err := c.svc.Find(ctx.Request().Route("id"))
	if err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusOK, c.resource(b, true))
}

func (c *BroadcastController) Store(ctx http.Context) http.Response {
	var in services.BroadcastInput
	if res, ok := bind(ctx, &in); !ok {
		return res
	}
	in.Account = account(ctx)
	b, err := c.svc.Create(in, userID(ctx))
	if err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusCreated, c.resource(b, true))
}

func (c *BroadcastController) Update(ctx http.Context) http.Response {
	var in services.BroadcastInput
	if res, ok := bind(ctx, &in); !ok {
		return res
	}
	in.Account = account(ctx)
	b, err := c.svc.Update(ctx.Request().Route("id"), in)
	if err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusOK, c.resource(b, true))
}

func (c *BroadcastController) Destroy(ctx http.Context) http.Response {
	if err := c.svc.Delete(ctx.Request().Route("id"), userID(ctx)); err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusOK, http.Json{"deleted": true})
}

func (c *BroadcastController) Duplicate(ctx http.Context) http.Response {
	b, err := c.svc.Duplicate(ctx.Request().Route("id"), userID(ctx))
	if err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusCreated, c.resource(b, true))
}

func (c *BroadcastController) Start(ctx http.Context) http.Response {
	run, err := c.svc.Start(ctx.Request().Route("id"), "manual", userID(ctx))
	if err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusAccepted, http.Json{"run_id": run.ID, "status": run.Status})
}

func (c *BroadcastController) Stop(ctx http.Context) http.Response {
	if err := c.svc.Stop(ctx.Request().Route("id"), userID(ctx)); err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusAccepted, http.Json{"status": "stopping"})
}

func (c *BroadcastController) Restart(ctx http.Context) http.Response {
	if err := c.svc.Restart(ctx.Request().Route("id"), userID(ctx)); err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusAccepted, http.Json{"status": "restarting"})
}

// Adjust changes the quality, source or overlay; a running broadcast restarts.
func (c *BroadcastController) Adjust(ctx http.Context) http.Response {
	var in services.AdjustInput
	if res, ok := bind(ctx, &in); !ok {
		return res
	}
	in.Account = account(ctx)
	b, restarted, err := c.svc.Adjust(ctx.Request().Route("id"), in, userID(ctx))
	if err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusOK, http.Json{"broadcast": c.resource(b, true), "restarted": restarted})
}

func (c *BroadcastController) Runs(ctx http.Context) http.Response {
	var runs []models.BroadcastRun
	if err := facades.Orm().Query().Where("broadcast_id", ctx.Request().Route("id")).
		Order("started_at desc").Limit(25).Find(&runs); err != nil {
		return fail(ctx, err)
	}
	return api.List(ctx, runs, nil)
}

func (c *BroadcastController) Events(ctx http.Context) http.Response {
	var events []models.BroadcastEvent
	if err := facades.Orm().Query().Where("broadcast_id", ctx.Request().Route("id")).
		Order("id desc").Limit(100).Find(&events); err != nil {
		return fail(ctx, err)
	}
	return api.List(ctx, events, nil)
}

// latestRunID returns ?run= if it belongs to the broadcast, else the newest run.
func latestRunID(ctx http.Context) (string, bool) {
	broadcastID := ctx.Request().Route("id")
	var run models.BroadcastRun
	q := facades.Orm().Query().Where("broadcast_id", broadcastID)
	if id := ctx.Request().Query("run"); id != "" {
		q = q.Where("id", id)
	}
	if err := q.Order("started_at desc").First(&run); err != nil || run.ID == "" {
		return "", false
	}
	return run.ID, true
}

// Logs returns the live buffer when the run is on this node, otherwise the
// persisted warnings and errors.
func (c *BroadcastController) Logs(ctx http.Context) http.Response {
	runID, ok := latestRunID(ctx)
	if !ok {
		return api.List(ctx, []any{}, map[string]any{"source": "none"})
	}
	var run models.BroadcastRun
	_ = facades.Orm().Query().Where("id", runID).First(&run)
	var lines []ffmpeg.LogLine
	if runner, err := services.RunnerFor(derefStr(run.ServerID)); err == nil {
		lines = runner.Logs(runID)
	}
	if lines != nil {
		return api.List(ctx, lines, map[string]any{"run_id": runID, "source": "live"})
	}
	var logs []models.BroadcastLog
	if err := facades.Orm().Query().Where("run_id", runID).Order("id asc").Limit(2000).Find(&logs); err != nil {
		return fail(ctx, err)
	}
	return api.List(ctx, logs, map[string]any{"run_id": runID, "source": "stored"})
}

func (c *BroadcastController) Statistics(ctx http.Context) http.Response {
	runID, ok := latestRunID(ctx)
	if !ok {
		return api.List(ctx, []any{}, nil)
	}
	limit, _ := strconv.Atoi(ctx.Request().Query("limit", "360"))
	if limit <= 0 || limit > 8640 {
		limit = 360
	}
	type row struct {
		Bucket        string  `json:"bucket"`
		FPS           float64 `json:"fps"`
		BitrateKbps   float64 `json:"bitrate_kbps"`
		Speed         float64 `json:"speed"`
		DroppedFrames int64   `json:"dropped_frames"`
	}
	var rows []row
	err := facades.Orm().Query().Raw(`SELECT strftime('%Y-%m-%dT%H:%M:%SZ', bucket) AS bucket, fps, bitrate_kbps, speed, dropped_frames
		FROM (SELECT * FROM broadcast_statistics WHERE run_id = ? ORDER BY bucket DESC LIMIT ?) s ORDER BY bucket`, runID, limit).Scan(&rows)
	if err != nil {
		return fail(ctx, err)
	}
	if rows == nil {
		rows = []row{}
	}
	return api.List(ctx, rows, map[string]any{"run_id": runID})
}

// DownloadLog streams the full (redacted) FFmpeg log of a run.
func (c *BroadcastController) DownloadLog(ctx http.Context) http.Response {
	runID, ok := latestRunID(ctx)
	if !ok || ctx.Request().Query("run") == "" {
		return api.Fail(ctx, http.StatusNotFound, api.CodeNotFound, "Run not found.")
	}
	path := platform.Get().Engine().LogPath(runID)
	if _, err := os.Stat(path); err != nil {
		return api.Fail(ctx, http.StatusNotFound, api.CodeNotFound, "No log file for this run here. Runs on remote servers keep their full log on that server.")
	}
	return ctx.Response().Download(path, "streamly-run-"+filepath.Base(runID)+".log")
}

func (c *BroadcastController) LiveTexts(ctx http.Context) http.Response {
	return api.List(ctx, c.svc.LiveTexts(ctx.Request().Route("id")), nil)
}

type liveTextRequest struct {
	Key  string `json:"key"`
	Text string `json:"text"`
}

func (c *BroadcastController) SetLiveText(ctx http.Context) http.Response {
	var in liveTextRequest
	if res, ok := bind(ctx, &in); !ok {
		return res
	}
	if err := c.svc.SetLiveText(ctx.Request().Route("id"), in.Key, in.Text, userID(ctx)); err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusOK, http.Json{"updated": true})
}

func derefStr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
