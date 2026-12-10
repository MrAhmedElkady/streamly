package v1

import (
	"context"
	"strconv"
	"time"

	"github.com/goravel/framework/contracts/http"

	"streamly/app/facades"
	"streamly/app/http/api"
	"streamly/app/models"
	"streamly/app/services"
	"streamly/internal/overlay"
)

type OverlayController struct{ svc *services.OverlayService }

func NewOverlayController() *OverlayController { return &OverlayController{svc: services.Overlays()} }

func (c *OverlayController) Index(ctx http.Context) http.Response {
	var list []models.OverlayTemplate
	if err := account(ctx).Scope(facades.Orm().Query(), "owner_id").With("Elements").Order("updated_at desc").Find(&list); err != nil {
		return fail(ctx, err)
	}
	out := make([]map[string]any, 0, len(list))
	for i := range list {
		out = append(out, services.TemplateResource(&list[i], false))
	}
	return api.List(ctx, out, nil)
}

func (c *OverlayController) Show(ctx http.Context) http.Response {
	t, err := c.svc.Find(ctx.Request().Route("id"))
	if err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusOK, services.TemplateResource(t, true))
}

func (c *OverlayController) Store(ctx http.Context) http.Response {
	var in services.TemplateInput
	if res, ok := bind(ctx, &in); !ok {
		return res
	}
	in.Account = account(ctx)
	t, err := c.svc.Create(in, userID(ctx))
	if err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusCreated, services.TemplateResource(t, true))
}

func (c *OverlayController) Update(ctx http.Context) http.Response {
	var in services.TemplateInput
	if res, ok := bind(ctx, &in); !ok {
		return res
	}
	in.Account = account(ctx)
	t, err := c.svc.Save(ctx.Request().Route("id"), in)
	if err != nil {
		return fail(ctx, err)
	}
	out := services.TemplateResource(t, true)
	// Running broadcasts that use it get the new version on air.
	actx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 60*time.Second)
	defer cancel()
	out["live"] = services.Broadcasts().ApplyOverlay(actx, t.ID)
	return api.Data(ctx, http.StatusOK, out)
}

func (c *OverlayController) Destroy(ctx http.Context) http.Response {
	if err := c.svc.Delete(ctx.Request().Route("id")); err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusOK, http.Json{"deleted": true})
}

func (c *OverlayController) Duplicate(ctx http.Context) http.Response {
	t, err := c.svc.Duplicate(ctx.Request().Route("id"), userID(ctx))
	if err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusCreated, services.TemplateResource(t, false))
}

type previewRequest struct {
	Scene    *overlay.Scene `json:"scene"`
	SourceID string         `json:"source_id"`
	AtMs     int64          `json:"at_ms"`
}

// Preview renders the posted scene with FFmpeg and returns a PNG, so the
// Studio can compare the real output with its canvas.
func (c *OverlayController) Preview(ctx http.Context) http.Response {
	var in previewRequest
	if res, ok := bind(ctx, &in); !ok {
		return res
	}
	if in.AtMs < 0 || in.AtMs > 24*3600*1000 {
		in.AtMs = 0
	}
	pctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 40*time.Second)
	defer cancel()
	if err := account(ctx).CheckField("source_id", "sources", in.SourceID); err != nil {
		return fail(ctx, err)
	}
	png, err := c.svc.Preview(pctx, account(ctx), in.Scene, in.SourceID, in.AtMs)
	if err != nil {
		return fail(ctx, err)
	}
	ctx.Response().Header("Cache-Control", "no-store")
	return ctx.Response().Data(http.StatusOK, "image/png", png)
}

// SourceSnapshot returns a frame of a source (Studio background).
func (c *OverlayController) SourceSnapshot(ctx http.Context) http.Response {
	at, _ := strconv.ParseInt(ctx.Request().Query("at_ms", "0"), 10, 64)
	pctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 40*time.Second)
	defer cancel()
	png, err := c.svc.Preview(pctx, account(ctx), nil, ctx.Request().Route("id"), at)
	if err != nil {
		return fail(ctx, err)
	}
	ctx.Response().Header("Cache-Control", "private, max-age=60")
	return ctx.Response().Data(http.StatusOK, "image/png", png)
}
