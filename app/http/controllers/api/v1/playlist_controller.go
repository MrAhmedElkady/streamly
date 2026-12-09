package v1

import (
	"context"
	"strconv"
	"time"

	"github.com/goravel/framework/contracts/http"

	"streamly/app/http/api"
	"streamly/app/services"
)

// PlaylistController serves saved IPTV playlists: the server downloads and
// stores them, and the panel (or any API client) browses them by group,
// page by page.
type PlaylistController struct{ svc *services.PlaylistService }

func NewPlaylistController() *PlaylistController {
	return &PlaylistController{svc: services.Playlists()}
}

func (c *PlaylistController) Index(ctx http.Context) http.Response {
	list, err := c.svc.List()
	if err != nil {
		return fail(ctx, err)
	}
	out := make([]map[string]any, 0, len(list))
	for i := range list {
		out = append(out, services.PlaylistResource(&list[i]))
	}
	return api.List(ctx, out, nil)
}

// Store adds a playlist from {url}, {upload_id} (a finished chunked upload)
// or {content}; it downloads in the background.
func (c *PlaylistController) Store(ctx http.Context) http.Response {
	var in services.PlaylistInput
	if res, ok := bind(ctx, &in); !ok {
		return res
	}
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	pl, err := c.svc.Create(rctx, in, userID(ctx))
	if err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusAccepted, services.PlaylistResource(pl))
}

// Show returns the playlist; when it is ready, its groups and counts too.
func (c *PlaylistController) Show(ctx http.Context) http.Response {
	id := ctx.Request().Route("id")
	pl, err := c.svc.Find(id)
	if err != nil {
		return fail(ctx, err)
	}
	out := services.PlaylistResource(pl)
	if pl.ChannelCount > 0 || pl.Status == "ready" {
		if groups, err := c.svc.Groups(ctx, id, ctx.Request().Query("kind", "")); err == nil {
			out["groups"] = groups
		}
		if kinds, err := c.svc.Kinds(ctx, id); err == nil {
			out["kinds"] = kinds
		}
	}
	return api.Data(ctx, http.StatusOK, out)
}

// Channels: ?group=&kind=live|movie|series&search=&page=1&per_page=100
func (c *PlaylistController) Channels(ctx http.Context) http.Response {
	q := services.ChannelQuery{
		Group:  ctx.Request().Query("group", ""),
		Kind:   ctx.Request().Query("kind", ""),
		Search: ctx.Request().Query("search", ""),
	}
	q.Page, _ = strconv.Atoi(ctx.Request().Query("page", "1"))
	q.PerPage, _ = strconv.Atoi(ctx.Request().Query("per_page", "100"))
	list, total, err := c.svc.Channels(ctx, ctx.Request().Route("id"), q)
	if err != nil {
		return fail(ctx, err)
	}
	perPage := min(max(q.PerPage, 1), 500)
	return api.List(ctx, list, map[string]any{"total": total, "page": max(q.Page, 1), "per_page": perPage,
		"pages": (total + int64(perPage) - 1) / int64(perPage)})
}

func (c *PlaylistController) Refresh(ctx http.Context) http.Response {
	pl, err := c.svc.Refresh(ctx.Request().Route("id"))
	if err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusAccepted, services.PlaylistResource(pl))
}

func (c *PlaylistController) Destroy(ctx http.Context) http.Response {
	if err := c.svc.Delete(ctx.Request().Route("id")); err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusOK, http.Json{"deleted": true})
}

// Import adds chosen channels ({indexes}) or a whole group ({group}) as sources.
func (c *PlaylistController) Import(ctx http.Context) http.Response {
	var in struct {
		Indexes []int64 `json:"indexes"`
		Group   string  `json:"group"`
	}
	if res, ok := bind(ctx, &in); !ok {
		return res
	}
	results, err := c.svc.ImportFromPlaylist(ctx, ctx.Request().Route("id"), in.Indexes, in.Group, userID(ctx))
	if err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusCreated, http.Json{"results": results})
}
