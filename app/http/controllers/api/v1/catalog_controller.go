package v1

import (
	"context"
	"time"

	"github.com/goravel/framework/contracts/http"

	"streamly/app/facades"
	"streamly/app/http/api"
	"streamly/app/models"
	"streamly/app/platform"
)

type CatalogController struct{}

func NewCatalogController() *CatalogController { return &CatalogController{} }

func (c *CatalogController) EncodingProfiles(ctx http.Context) http.Response {
	var list []models.EncodingProfile
	if err := facades.Orm().Query().Order("is_system desc").Order("name").Find(&list); err != nil {
		return fail(ctx, err)
	}
	return api.List(ctx, list, nil)
}

// Capabilities returns what FFmpeg can do on this server (?refresh=1 re-detects).
func (c *CatalogController) Capabilities(ctx http.Context) http.Response {
	p := platform.Get()
	caps := p.Capabilities()
	if caps == nil || ctx.Request().QueryBool("refresh") {
		dctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 60*time.Second)
		defer cancel()
		var err error
		if caps, err = p.DetectCapabilities(dctx); err != nil {
			return api.Fail(ctx, http.StatusServiceUnavailable, "ffmpeg_unavailable", "FFmpeg could not be found or run on this server.")
		}
	}
	return api.Data(ctx, http.StatusOK, http.Json{
		"version": caps.Version, "ffprobe_version": caps.FFprobeVersion, "encoders": caps.Encoders,
		"hardware_tried": caps.HardwareTried, "rtmps": caps.SupportsRTMPS(), "filters": caps.Filters, "muxers": caps.Muxers,
		"detected_at": caps.DetectedAt, "hwaccels": caps.Hwaccels, "hw_decoders": caps.HWDecoders, "gpus": caps.GPUs,
		"active_runs": len(p.Engine().Active()), "max_runs": p.MaxRuns,
	})
}
