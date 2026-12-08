package v1

import (
	"context"
	"time"

	"github.com/goravel/framework/contracts/http"

	"streamly/app/facades"
	"streamly/app/http/api"
	"streamly/app/models"
	"streamly/app/services"
)

type SourceController struct{ svc *services.SourceService }

func NewSourceController() *SourceController { return &SourceController{svc: services.Sources()} }

func (c *SourceController) Index(ctx http.Context) http.Response {
	var sources []models.Source
	q := facades.Orm().Query().Order("created_at desc")
	if search := ctx.Request().Query("search"); search != "" {
		q = q.Where("name ILIKE ?", "%"+search+"%")
	}
	if typ := ctx.Request().Query("type"); typ != "" {
		q = q.Where("type", typ)
	}
	if err := q.Limit(500).Find(&sources); err != nil {
		return fail(ctx, err)
	}
	out := make([]map[string]any, 0, len(sources))
	for i := range sources {
		out = append(out, services.SourceResource(&sources[i]))
	}
	return api.List(ctx, out, nil)
}

func (c *SourceController) Show(ctx http.Context) http.Response {
	src, err := c.svc.Find(ctx.Request().Route("id"))
	if err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusOK, services.SourceResource(src))
}

func (c *SourceController) Store(ctx http.Context) http.Response {
	var in services.SourceInput
	if res, ok := bind(ctx, &in); !ok {
		return res
	}
	src, err := c.svc.Create(ctx, in, userID(ctx))
	if err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusCreated, services.SourceResource(src))
}

func (c *SourceController) Update(ctx http.Context) http.Response {
	var in services.SourceInput
	if res, ok := bind(ctx, &in); !ok {
		return res
	}
	src, err := c.svc.Update(ctx, ctx.Request().Route("id"), in)
	if err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusOK, services.SourceResource(src))
}

func (c *SourceController) Destroy(ctx http.Context) http.Response {
	if err := c.svc.Delete(ctx.Request().Route("id")); err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusOK, http.Json{"deleted": true})
}

// Probe re-checks a source now and returns the result (bounded to 45s).
func (c *SourceController) Probe(ctx http.Context) http.Response {
	pctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 45*time.Second)
	defer cancel()
	src, err := c.svc.ProbeNow(pctx, ctx.Request().Route("id"))
	if err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusOK, services.SourceResource(src))
}
