package v1

import (
	"context"
	"errors"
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
	q := account(ctx).Scope(facades.Orm().Query(), "owner_id").Order("created_at desc")
	if search := ctx.Request().Query("search"); search != "" {
		q = q.Where("name LIKE ?", "%"+search+"%")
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
	in.Account = account(ctx)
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
	in.Account = account(ctx)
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

// ReadM3U reads an IPTV/M3U channel playlist (URL or text) and lists its
// channels without saving anything.
func (c *SourceController) ReadM3U(ctx http.Context) http.Response {
	var in services.M3UInput
	if res, ok := bind(ctx, &in); !ok {
		return res
	}
	channels, err := c.svc.ReadM3U(ctx, in)
	if err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusOK, http.Json{"channels": channels, "max_import": services.MaxImportChannels})
}

// ImportChannels creates one source per chosen channel.
func (c *SourceController) ImportChannels(ctx http.Context) http.Response {
	var in struct {
		Channels []services.ImportChannel `json:"channels"`
	}
	if res, ok := bind(ctx, &in); !ok {
		return res
	}
	results, err := c.svc.ImportChannels(ctx, in.Channels, userID(ctx))
	if err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusCreated, http.Json{"results": results})
}

// Preview serves the live 360p preview of a source (Studio background):
// GET …/preview/index.m3u8 starts it and waits for the first segments; the
// segments follow. It stops by itself when nobody asks for it.
func (c *SourceController) Preview(ctx http.Context) http.Response {
	id, file := ctx.Request().Route("id"), ctx.Request().Route("file")
	ctx.Response().Header("Cache-Control", "no-store")
	if file == "index.m3u8" {
		pctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		b, err := services.Previews().Playlist(pctx, id)
		if err != nil {
			return fail(ctx, err)
		}
		return ctx.Response().Data(http.StatusOK, "application/vnd.apple.mpegurl", b)
	}
	b, err := services.Previews().Segment(id, file)
	if err != nil {
		if errors.Is(err, services.ErrPreviewFile) {
			return api.Fail(ctx, http.StatusNotFound, api.CodeNotFound, "Not found.")
		}
		return fail(ctx, err)
	}
	return ctx.Response().Data(http.StatusOK, "video/mp2t", b)
}

// StopPreview ends a source preview now (the player closed).
func (c *SourceController) StopPreview(ctx http.Context) http.Response {
	services.Previews().StopAndWait(ctx.Request().Route("id"))
	return api.Data(ctx, http.StatusOK, http.Json{"stopped": true})
}

// Frame returns the latest frame of a source written by a broadcast that is
// using it on this server (about one per second), for the Studio when the
// source can't be opened again (IPTV accounts allow one connection).
func (c *SourceController) Frame(ctx http.Context) http.Response {
	b, err := services.Broadcasts().SourceSnapshot(ctx.Request().Route("id"))
	if err != nil {
		return fail(ctx, err)
	}
	ctx.Response().Header("Cache-Control", "no-store")
	return ctx.Response().Data(http.StatusOK, "image/jpeg", b)
}
