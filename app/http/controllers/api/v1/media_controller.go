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
)

type MediaController struct{ svc *services.MediaService }

func NewMediaController() *MediaController { return &MediaController{svc: services.Media()} }

func (c *MediaController) Index(ctx http.Context) http.Response {
	var assets []models.MediaAsset
	q := account(ctx).Scope(facades.Orm().Query(), "owner_id").Where("deleted_at IS NULL").Order("created_at desc")
	if folder := ctx.Request().Query("folder_id"); folder == "root" {
		q = q.Where("folder_id IS NULL")
	} else if folder != "" {
		q = q.Where("folder_id", folder)
	}
	if kind := ctx.Request().Query("kind"); kind != "" {
		q = q.Where("kind", kind)
	}
	if search := ctx.Request().Query("search"); search != "" {
		q = q.Where("name LIKE ?", "%"+search+"%")
	}
	if err := q.Limit(1000).Find(&assets); err != nil {
		return fail(ctx, err)
	}
	out := make([]map[string]any, 0, len(assets))
	for i := range assets {
		out = append(out, services.AssetResource(&assets[i]))
	}
	return api.List(ctx, out, nil)
}

func (c *MediaController) Show(ctx http.Context) http.Response {
	a, err := c.svc.Find(ctx.Request().Route("id"))
	if err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusOK, services.AssetResource(a))
}

func (c *MediaController) Update(ctx http.Context) http.Response {
	var in services.AssetUpdate
	if res, ok := bind(ctx, &in); !ok {
		return res
	}
	if in.FolderID != nil {
		if err := account(ctx).CheckField("folder_id", "media_folders", *in.FolderID); err != nil {
			return fail(ctx, err)
		}
	}
	a, err := c.svc.Update(ctx.Request().Route("id"), in)
	if err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusOK, services.AssetResource(a))
}

func (c *MediaController) Destroy(ctx http.Context) http.Response {
	if err := c.svc.Delete(ctx.Request().Route("id")); err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusOK, http.Json{"deleted": true})
}

// File serves the original. SVGs get a locked-down CSP in case they are
// opened directly.
func (c *MediaController) File(ctx http.Context) http.Response {
	a, err := c.svc.Find(ctx.Request().Route("id"))
	if err != nil {
		return fail(ctx, err)
	}
	ctx.Response().Header("Content-Type", a.MimeType)
	ctx.Response().Header("Cache-Control", "private, max-age=31536000, immutable")
	ctx.Response().Header("X-Content-Type-Options", "nosniff")
	ctx.Response().Header("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	return ctx.Response().File(c.svc.Abs(a.StoragePath))
}

func (c *MediaController) Thumbnail(ctx http.Context) http.Response {
	a, err := c.svc.Find(ctx.Request().Route("id"))
	if err != nil {
		return fail(ctx, err)
	}
	if a.ThumbnailPath == nil {
		if a.MimeType == "image/svg+xml" {
			return c.File(ctx)
		}
		return api.Fail(ctx, http.StatusNotFound, api.CodeNotFound, "No thumbnail.")
	}
	ctx.Response().Header("Cache-Control", "private, max-age=86400")
	return ctx.Response().File(c.svc.Abs(*a.ThumbnailPath))
}

type beginUploadRequest struct {
	Filename string  `json:"filename"`
	Size     int64   `json:"size"`
	FolderID *string `json:"folder_id"`
}

func (c *MediaController) BeginUpload(ctx http.Context) http.Response {
	var in beginUploadRequest
	if res, ok := bind(ctx, &in); !ok {
		return res
	}
	if in.FolderID != nil {
		if err := account(ctx).CheckField("folder_id", "media_folders", *in.FolderID); err != nil {
			return fail(ctx, err)
		}
	}
	up, err := c.svc.BeginUpload(userID(ctx), in.Filename, in.Size, in.FolderID)
	if err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusCreated, http.Json{"upload_id": up.ID, "chunk_size": 2 << 20})
}

// Chunk takes the raw body as the bytes at ?offset=.
func (c *MediaController) Chunk(ctx http.Context) http.Response {
	offset, err := strconv.ParseInt(ctx.Request().Query("offset", "-1"), 10, 64)
	if err != nil || offset < 0 {
		return api.Fail(ctx, http.StatusBadRequest, api.CodeValidation, "offset is required.")
	}
	next, err := c.svc.WriteChunk(ctx.Request().Route("upload"), userID(ctx), offset, ctx.Request().Origin().Body)
	if err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusOK, http.Json{"offset": next})
}

func (c *MediaController) UploadStatus(ctx http.Context) http.Response {
	off, err := c.svc.UploadOffset(ctx.Request().Route("upload"), userID(ctx))
	if err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusOK, http.Json{"offset": off})
}

func (c *MediaController) CompleteUpload(ctx http.Context) http.Response {
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
	defer cancel()
	a, err := c.svc.CompleteUpload(cctx, ctx.Request().Route("upload"), userID(ctx))
	if err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusCreated, services.AssetResource(a))
}

func (c *MediaController) Folders(ctx http.Context) http.Response {
	var folders []models.MediaFolder
	if err := account(ctx).Scope(facades.Orm().Query(), "owner_id").Order("name").Find(&folders); err != nil {
		return fail(ctx, err)
	}
	return api.List(ctx, folders, nil)
}

type folderRequest struct {
	Name     string  `json:"name"`
	ParentID *string `json:"parent_id"`
}

func (c *MediaController) CreateFolder(ctx http.Context) http.Response {
	var in folderRequest
	if res, ok := bind(ctx, &in); !ok {
		return res
	}
	if in.ParentID != nil {
		if err := account(ctx).CheckField("parent_id", "media_folders", *in.ParentID); err != nil {
			return fail(ctx, err)
		}
	}
	f, err := c.svc.CreateFolder(in.Name, in.ParentID, userID(ctx))
	if err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusCreated, f)
}

func (c *MediaController) RenameFolder(ctx http.Context) http.Response {
	var in folderRequest
	if res, ok := bind(ctx, &in); !ok {
		return res
	}
	if err := c.svc.RenameFolder(ctx.Request().Route("id"), in.Name); err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusOK, http.Json{"renamed": true})
}

func (c *MediaController) DeleteFolder(ctx http.Context) http.Response {
	if err := c.svc.DeleteFolder(ctx.Request().Route("id")); err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusOK, http.Json{"deleted": true})
}

func (c *MediaController) Fonts(ctx http.Context) http.Response {
	return api.List(ctx, services.Fonts(), nil)
}

func (c *MediaController) FontFile(ctx http.Context) http.Response {
	path, ok := services.FontPath(ctx.Request().Route("id"))
	if !ok {
		return api.Fail(ctx, http.StatusNotFound, api.CodeNotFound, "Font not found.")
	}
	ctx.Response().Header("Cache-Control", "private, max-age=604800")
	return ctx.Response().File(path)
}
