package v1

import (
	"encoding/json"

	"github.com/goravel/framework/contracts/http"

	"streamly/app/authz"
	"streamly/app/facades"
	"streamly/app/http/api"
	"streamly/app/platform"
	"streamly/app/services"
)

type SettingsController struct{}

func NewSettingsController() *SettingsController { return &SettingsController{} }

func (c *SettingsController) Index(ctx http.Context) http.Response {
	out := http.Json{"settings": services.Settings()}
	// Server paths and the egress allow-list are only shown to people who
	// manage the system: to everyone else they are just reconnaissance.
	granted, _ := ctx.Value(api.PermissionsKey).([]string)
	if !authz.Allows(granted, "settings.manage") {
		return api.Data(ctx, http.StatusOK, out)
	}
	p := platform.Get()
	cfg := facades.Config()
	// Server configuration comes from the environment; shown read-only.
	out["environment"] = http.Json{
		"ffmpeg_path": p.FFmpegPath, "ffprobe_path": p.FFprobePath, "media_root": p.MediaRoot,
		"stop_grace_seconds": int(p.StopGrace.Seconds()), "max_concurrent_runs": p.MaxRuns,
		"egress_allow": cfg.Get("streamly.egress_allow"), "session_lifetime_minutes": cfg.GetInt("session.lifetime"),
		"app_url": cfg.GetString("http.url"), "mail_configured": cfg.GetString("mail.host") != "",
	}
	return api.Data(ctx, http.StatusOK, out)
}

func (c *SettingsController) Update(ctx http.Context) http.Response {
	var body struct {
		Value json.RawMessage `json:"value"`
	}
	if res, ok := bind(ctx, &body); !ok {
		return res
	}
	v, err := services.SaveSetting(ctx.Request().Route("key"), body.Value, userID(ctx))
	if err != nil {
		return fail(ctx, err)
	}
	services.NewAuditService().Record(ctx, services.AuditEntry{ActorID: userID(ctx), Action: "settings.updated", SubjectType: "setting",
		Changes: map[string]any{"key": ctx.Request().Route("key")}})
	return api.Data(ctx, http.StatusOK, v)
}

func (c *SettingsController) Export(ctx http.Context) http.Response {
	f, err := services.ExportBroadcasts(account(ctx))
	if err != nil {
		return fail(ctx, err)
	}
	b, _ := json.MarshalIndent(f, "", "  ")
	ctx.Response().Header("Content-Disposition", `attachment; filename="streamly-broadcasts.json"`)
	return ctx.Response().Data(http.StatusOK, "application/json", b)
}

func (c *SettingsController) Import(ctx http.Context) http.Response {
	var f services.ExportFile
	if res, ok := bind(ctx, &f); !ok {
		return res
	}
	results, err := services.ImportBroadcasts(account(ctx), f, userID(ctx))
	if err != nil {
		return fail(ctx, err)
	}
	return api.List(ctx, results, nil)
}
