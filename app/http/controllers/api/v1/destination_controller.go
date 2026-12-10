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

type DestinationController struct{ svc *services.DestinationService }

func NewDestinationController() *DestinationController {
	return &DestinationController{svc: services.Destinations()}
}

func (c *DestinationController) Platforms(ctx http.Context) http.Response {
	return api.Data(ctx, http.StatusOK, services.DestinationPlatforms)
}

func (c *DestinationController) Index(ctx http.Context) http.Response {
	var list []models.Destination
	if err := account(ctx).Scope(facades.Orm().Query(), "owner_id").Order("created_at desc").Limit(500).Find(&list); err != nil {
		return fail(ctx, err)
	}
	out := make([]map[string]any, 0, len(list))
	for i := range list {
		out = append(out, services.DestinationResource(&list[i]))
	}
	return api.List(ctx, out, nil)
}

func (c *DestinationController) Show(ctx http.Context) http.Response {
	d, err := c.svc.Find(ctx.Request().Route("id"))
	if err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusOK, services.DestinationResource(d))
}

func (c *DestinationController) Store(ctx http.Context) http.Response {
	var in services.DestinationInput
	if res, ok := bind(ctx, &in); !ok {
		return res
	}
	d, err := c.svc.Create(ctx, in, userID(ctx))
	if err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusCreated, services.DestinationResource(d))
}

func (c *DestinationController) Update(ctx http.Context) http.Response {
	var in services.DestinationInput
	if res, ok := bind(ctx, &in); !ok {
		return res
	}
	d, err := c.svc.Update(ctx, ctx.Request().Route("id"), in)
	if err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusOK, services.DestinationResource(d))
}

func (c *DestinationController) Destroy(ctx http.Context) http.Response {
	if err := c.svc.Delete(ctx.Request().Route("id")); err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusOK, http.Json{"deleted": true})
}

// Test sends a 5-second test pattern to the destination (it really publishes).
func (c *DestinationController) Test(ctx http.Context) http.Response {
	tctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 40*time.Second)
	defer cancel()
	res, err := c.svc.Test(tctx, ctx.Request().Route("id"))
	if err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusOK, res)
}

func (c *DestinationController) History(ctx http.Context) http.Response {
	rows, err := c.svc.History(ctx.Request().Route("id"), 30)
	if err != nil {
		return fail(ctx, err)
	}
	return api.List(ctx, rows, nil)
}
