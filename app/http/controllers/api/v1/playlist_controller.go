package v1

import (
	"context"
	"errors"
	"fmt"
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
	list, err := c.svc.List(account(ctx))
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

func channelIndex(ctx http.Context) (int64, bool) {
	n, err := strconv.ParseInt(ctx.Request().Route("index"), 10, 64)
	return n, err == nil && n > 0
}

// ChannelURL returns a channel's full link, for copying (sources.manage:
// the link carries the account's credentials).
func (c *PlaylistController) ChannelURL(ctx http.Context) http.Response {
	idx, ok := channelIndex(ctx)
	if !ok {
		return api.Fail(ctx, http.StatusNotFound, api.CodeNotFound, "Not found.")
	}
	ch, err := c.svc.Channel(ctx, ctx.Request().Route("id"), idx)
	if err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusOK, http.Json{"name": ch.Name, "url": ch.URL, "user_agent": ch.UserAgent, "referer": ch.Referer})
}

// ChannelPreview plays a channel in the panel: …/preview/index.m3u8 starts
// a light 360p preview, the segments follow.
func (c *PlaylistController) ChannelPreview(ctx http.Context) http.Response {
	id, file := ctx.Request().Route("id"), ctx.Request().Route("file")
	idx, ok := channelIndex(ctx)
	if !ok {
		return api.Fail(ctx, http.StatusNotFound, api.CodeNotFound, "Not found.")
	}
	key := fmt.Sprintf("pl-%s-%d", id, idx)
	ctx.Response().Header("Cache-Control", "no-store")
	if file == "index.m3u8" {
		pctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		b, err := services.Previews().PlaylistFor(pctx, key, c.svc.ChannelPreview(id, idx))
		if err != nil {
			return fail(ctx, err)
		}
		return ctx.Response().Data(http.StatusOK, "application/vnd.apple.mpegurl", b)
	}
	b, err := services.Previews().Segment(key, file)
	if err != nil {
		if errors.Is(err, services.ErrPreviewFile) {
			return api.Fail(ctx, http.StatusNotFound, api.CodeNotFound, "Not found.")
		}
		return fail(ctx, err)
	}
	return ctx.Response().Data(http.StatusOK, "video/mp2t", b)
}

// StopChannelPreview ends a channel preview now (the player closed), which
// frees the IPTV account's connection.
func (c *PlaylistController) StopChannelPreview(ctx http.Context) http.Response {
	idx, _ := channelIndex(ctx)
	services.Previews().StopAndWait(fmt.Sprintf("pl-%s-%d", ctx.Request().Route("id"), idx))
	return api.Data(ctx, http.StatusOK, http.Json{"stopped": true})
}
