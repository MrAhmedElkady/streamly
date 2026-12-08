package v1

import (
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
