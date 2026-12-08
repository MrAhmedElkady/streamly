package v1

import (
	"streamly/app/services"
	"streamly/internal/buildinfo"
	"time"

	"github.com/goravel/framework/contracts/http"
	"github.com/goravel/framework/support"

	"streamly/app/facades"
	"streamly/app/http/api"
)

type SystemController struct{}

func NewSystemController() *SystemController {
	return &SystemController{}
}

// Health is unauthenticated and reveals nothing beyond up/down per dependency.
func (c *SystemController) Health(ctx http.Context) http.Response {
	checks := http.Json{"database": "ok", "cache": "ok"}
	status := http.StatusOK
	if _, err := facades.Orm().Query().Exec("SELECT 1"); err != nil {
		checks["database"], status = "down", http.StatusServiceUnavailable
	}
	if err := facades.Cache().Put("health:ping", "1", 10*time.Second); err != nil {
		checks["cache"], status = "down", http.StatusServiceUnavailable
	}
	return api.Data(ctx, status, http.Json{"status": map[bool]string{true: "ok", false: "degraded"}[status == http.StatusOK], "checks": checks})
}

// Info is authenticated: app name and framework version for the About panel.
func (c *SystemController) Info(ctx http.Context) http.Response {
	return api.Data(ctx, http.StatusOK, http.Json{
		"name":            facades.Config().GetString("app.name"),
		"env":             facades.Config().GetString("app.env"),
		"version":         buildinfo.Version,
		"goravel_version": support.Version,
	})
}

// Update reports the running version, the latest release and the progress of
// an update. ?refresh=1 checks GitHub now instead of using the 10-minute cache.
func (c *SystemController) Update(ctx http.Context) http.Response {
	info := services.Updates().Info(ctx, ctx.Request().Query("refresh") == "1")
	return api.Data(ctx, http.StatusOK, info)
}

// RequestUpdate asks the root-run updater to install a release.
func (c *SystemController) RequestUpdate(ctx http.Context) http.Response {
	var in struct {
		Version string `json:"version"`
	}
	if res, ok := bind(ctx, &in); !ok {
		return res
	}
	st, err := services.Updates().Request(in.Version)
	if err != nil {
		return fail(ctx, err)
	}
	services.NewAuditService().Record(ctx, services.AuditEntry{Action: "system.update_requested", ActorID: userID(ctx),
		SubjectType: "system", Changes: map[string]any{"from": buildinfo.Version, "to": in.Version}})
	return api.Data(ctx, http.StatusAccepted, st)
}
