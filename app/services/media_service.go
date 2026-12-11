package services

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/goravel/framework/contracts/database/orm"
	"github.com/spf13/cast"

	"streamly/app/facades"
	"streamly/app/models"
	"streamly/app/platform"
	"streamly/internal/ffmpeg"
	"streamly/internal/media"
	"streamly/internal/sqlitedb"
)

// Upload limits per kind, in bytes.
var uploadLimits = map[media.Kind]int64{
	media.KindImage: 25 << 20,
	media.KindFont:  15 << 20,
	media.KindAudio: 500 << 20,
}

const maxChunk = 3 << 20 // must stay under the 4 MB HTTP body limit

// pendingUpload is kept in the cache between chunks.
type pendingUpload struct {
	ID       string  `json:"id"`
	UserID   string  `json:"user_id"`
	Filename string  `json:"filename"`
	Size     int64   `json:"size"`
	FolderID *string `json:"folder_id"`
	TempPath string  `json:"temp_path"`
}

type MediaService struct{ p *platform.Platform }

func Media() *MediaService { return &MediaService{p: platform.Get()} }

func (s *MediaService) maxVideoBytes() int64 {
	mb := cast.ToInt64(facades.Config().Env("STREAMLY_MAX_UPLOAD_MB", 4096))
	return mb << 20
}

func (s *MediaService) tmpDir() string   { return filepath.Join(s.p.MediaRoot, ".uploads") }
func (s *MediaService) thumbDir() string { return filepath.Join(s.p.MediaRoot, ".thumbs") }
func (s *MediaService) Abs(rel string) string {
	return filepath.Join(s.p.MediaRoot, filepath.Clean("/"+rel))
}

// BeginUpload reserves an upload and returns its id.
func (s *MediaService) BeginUpload(userID, filename string, size int64, folderID *string) (*pendingUpload, error) {
	filename = strings.TrimSpace(filepath.Base(filename))
	if filename == "" || filename == "." || len(filename) > 255 {
		return nil, fieldError("filename", "The file needs a name.")
	}
	if size <= 0 {
		return nil, fieldError("size", "The file is empty.")
	}
	if size > s.maxVideoBytes() {
		return nil, fieldError("size", fmt.Sprintf("Files can be at most %d MB.", s.maxVideoBytes()>>20))
	}
	if err := CheckStorage(userID, size); err != nil {
		return nil, err
	}
	if folderID != nil && *folderID != "" {
		if ok, _ := facades.Orm().Query().Model(&models.MediaFolder{}).Where("id", *folderID).Exists(); !ok {
			return nil, fieldError("folder_id", "That folder doesn't exist.")
		}
	} else {
		folderID = nil
	}
	if err := os.MkdirAll(s.tmpDir(), 0o750); err != nil {
		return nil, err
	}
	up := &pendingUpload{ID: models.NewID(), UserID: userID, Filename: filename, Size: size, FolderID: folderID}
	up.TempPath = filepath.Join(s.tmpDir(), up.ID+".part")
	f, err := os.OpenFile(up.TempPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o640)
	if err != nil {
		return nil, err
	}
	f.Close()
	return up, s.saveUpload(up)
}

func (s *MediaService) saveUpload(up *pendingUpload) error {
	b, _ := json.Marshal(up)
	return facades.Cache().Put("upload:"+up.ID, string(b), 24*time.Hour)
}

func (s *MediaService) loadUpload(id, userID string) (*pendingUpload, error) {
	raw, ok := facades.Cache().Get("upload:" + id).(string)
	if !ok {
		return nil, ErrNotFound
	}
	var up pendingUpload
	if json.Unmarshal([]byte(raw), &up) != nil || up.UserID != userID {
		return nil, ErrNotFound
	}
	return &up, nil
}

// WriteChunk appends a chunk at offset; offset must equal the bytes received
// so far (so a client can resume after a failure by asking for the offset).
func (s *MediaService) WriteChunk(id, userID string, offset int64, body io.Reader) (int64, error) {
	up, err := s.loadUpload(id, userID)
	if err != nil {
		return 0, err
	}
	f, err := os.OpenFile(up.TempPath, os.O_WRONLY, 0o640)
	if err != nil {
		return 0, ErrNotFound
	}
	defer f.Close()
	info, _ := f.Stat()
	if offset != info.Size() {
		return info.Size(), &ConflictError{Message: fmt.Sprintf("Expected offset %d.", info.Size())}
	}
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return offset, err
	}
	n, err := io.Copy(f, io.LimitReader(body, maxChunk+1))
	if err != nil {
		return offset, err
	}
	if n > maxChunk || offset+n > up.Size {
		_ = f.Truncate(offset)
		return offset, fieldError("chunk", "Chunk is larger than allowed or past the declared size.")
	}
	return offset + n, nil
}

// UploadOffset reports how many bytes have arrived (for resuming).
func (s *MediaService) UploadOffset(id, userID string) (int64, error) {
	up, err := s.loadUpload(id, userID)
	if err != nil {
		return 0, err
	}
	info, err := os.Stat(up.TempPath)
	if err != nil {
		return 0, ErrNotFound
	}
	return info.Size(), nil
}

// CompleteUpload checks the content, stores it content-addressed and creates
// the asset. Thumbnails are generated in the background.
func (s *MediaService) CompleteUpload(ctx context.Context, id, userID string) (*models.MediaAsset, error) {
	up, err := s.loadUpload(id, userID)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = os.Remove(up.TempPath)
		facades.Cache().Forget("upload:" + id)
	}()
	info, err := os.Stat(up.TempPath)
	if err != nil || info.Size() != up.Size {
		return nil, &ConflictError{Message: "The upload is incomplete."}
	}

	f, err := os.Open(up.TempPath)
	if err != nil {
		return nil, err
	}
	head := make([]byte, 512)
	n, _ := io.ReadFull(f, head)
	f.Close()
	kind, mime, ext := media.Sniff(head[:n])

	var probe *ffmpeg.MediaInfo
	if kind == media.KindUnknown || kind == media.KindImage && mime != "image/svg+xml" {
		probe, err = ffmpeg.Probe(ctx, ffmpeg.ExecRunner{}, s.p.FFprobePath, up.TempPath, ffmpeg.ProbeOptions{ProtocolWhitelist: "file", Timeout: 30 * time.Second})
		if err != nil && kind == media.KindUnknown {
			return nil, fieldError("file", "This file type isn't supported. Upload PNG, JPEG, WebP, GIF, SVG, a video, an audio file, or a TTF/OTF font.")
		}
	}
	if kind == media.KindUnknown {
		kind, mime, ext = classifyProbed(probe)
		if kind == media.KindUnknown {
			return nil, fieldError("file", "This file has no playable video or audio.")
		}
	}
	if mime == "image/svg+xml" {
		data, err := os.ReadFile(up.TempPath)
		if err != nil {
			return nil, err
		}
		if err := media.ValidateSVG(data); err != nil {
			return nil, fieldError("file", capitalize(err.Error())+".")
		}
	}
	limit := uploadLimits[kind]
	if kind == media.KindVideo {
		limit = s.maxVideoBytes()
	}
	if up.Size > limit {
		return nil, fieldError("file", fmt.Sprintf("%s files can be at most %d MB.", capitalize(string(kind)), limit>>20))
	}

	sum, err := hashFile(up.TempPath)
	if err != nil {
		return nil, err
	}
	rel := filepath.Join("assets", sum[:2], sum+ext)
	abs := s.Abs(rel)
	if _, err := os.Stat(abs); errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(filepath.Dir(abs), 0o750); err != nil {
			return nil, err
		}
		if err := os.Rename(up.TempPath, abs); err != nil {
			return nil, err
		}
		_ = os.Chmod(abs, 0o640)
	}

	name := strings.TrimSuffix(up.Filename, filepath.Ext(up.Filename))
	asset := &models.MediaAsset{
		Model: models.Model{ID: models.NewID()}, FolderID: up.FolderID, Kind: string(kind), Name: truncate(name, 200),
		OriginalFilename: up.Filename, MimeType: mime, SizeBytes: up.Size, SHA256: sum, StoragePath: rel,
		Metadata: map[string]any{}, Status: "processing", UploadedBy: &up.UserID, OwnerID: OwnerFor(up.UserID),
	}
	if probe != nil {
		if probe.Video != nil {
			asset.Width, asset.Height = &probe.Video.Width, &probe.Video.Height
			asset.Metadata["video"] = probe.Video
		}
		if probe.Audio != nil {
			asset.Metadata["audio"] = probe.Audio
		}
		if probe.DurationSec > 0 && kind != media.KindImage {
			ms := int64(probe.DurationSec * 1000)
			asset.DurationMs = &ms
		}
		asset.Metadata["format"] = probe.FormatName
	}
	if kind == media.KindFont {
		asset.Status = "ready"
	}
	if err := facades.Orm().Query().Create(asset); err != nil {
		return nil, err
	}
	if asset.Status == "processing" {
		go s.makeThumbnail(asset.ID)
	}
	return asset, nil
}

func classifyProbed(p *ffmpeg.MediaInfo) (media.Kind, string, string) {
	if p == nil {
		return media.KindUnknown, "", ""
	}
	f := p.FormatName
	switch {
	case p.Video != nil && strings.Contains(f, "mp4") || strings.Contains(f, "mov"):
		if p.Video == nil {
			return media.KindAudio, "audio/mp4", ".m4a"
		}
		return media.KindVideo, "video/mp4", ".mp4"
	case strings.Contains(f, "matroska") || strings.Contains(f, "webm"):
		if p.Video == nil {
			return media.KindAudio, "audio/webm", ".mka"
		}
		return media.KindVideo, "video/x-matroska", ".mkv"
	case strings.Contains(f, "mpegts") && p.Video != nil:
		return media.KindVideo, "video/mp2t", ".ts"
	case strings.Contains(f, "flv") && p.Video != nil:
		return media.KindVideo, "video/x-flv", ".flv"
	case p.Video == nil && p.Audio != nil:
		ext := map[string]string{"mp3": ".mp3", "wav": ".wav", "ogg": ".ogg", "flac": ".flac", "aac": ".aac"}[strings.Split(f, ",")[0]]
		if ext == "" {
			return media.KindUnknown, "", ""
		}
		return media.KindAudio, "audio/" + strings.TrimPrefix(ext, "."), ext
	}
	return media.KindUnknown, "", ""
}

func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// makeThumbnail renders a 480px-wide PNG (keeps transparency for logos).
func (s *MediaService) makeThumbnail(id string) {
	var a models.MediaAsset
	if err := facades.Orm().Query().Where("id", id).First(&a); err != nil || a.ID == "" {
		return
	}
	_ = os.MkdirAll(s.thumbDir(), 0o750)
	rel := filepath.Join(".thumbs", a.ID+".png")
	args := []string{"-hide_banner", "-loglevel", "error", "-y", "-protocol_whitelist", "file"}
	if a.Kind == "video" {
		seek := "1"
		if a.DurationMs != nil && *a.DurationMs < 2000 {
			seek = "0"
		}
		args = append(args, "-ss", seek)
	}
	if a.Kind == "audio" {
		args = append(args, "-i", s.Abs(a.StoragePath), "-filter_complex", "showwavespic=s=480x120:colors=0x7a9ef0", "-frames:v", "1", s.Abs(rel))
	} else {
		args = append(args, "-i", s.Abs(a.StoragePath), "-frames:v", "1", "-vf", "scale='min(480,iw)':-2", s.Abs(rel))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	_, stderr, err := ffmpeg.ExecRunner{}.Run(ctx, nil, s.p.FFmpegPath, args...)
	update := map[string]any{"status": "ready"}
	if err == nil {
		update["thumbnail_path"] = rel
	} else {
		s.p.Logger.Warn("thumbnail failed", "asset_id", id, "error", strings.TrimSpace(string(stderr)))
	}
	_, _ = facades.Orm().Query().Model(&models.MediaAsset{}).Where("id", id).Update(update)
	a.Status = "ready"
	if err == nil {
		a.ThumbnailPath = &rel
	}
	PublishOwned("media", a.OwnerID, "media.ready", AssetResource(&a), false)
}

func (s *MediaService) Find(id string) (*models.MediaAsset, error) {
	var a models.MediaAsset
	if err := facades.Orm().Query().Where("id", id).Where("deleted_at IS NULL").First(&a); err != nil || a.ID == "" {
		return nil, ErrNotFound
	}
	return &a, nil
}

type AssetUpdate struct {
	Name     *string `json:"name"`
	FolderID *string `json:"folder_id"` // "" moves to the root
}

func (s *MediaService) Update(id string, in AssetUpdate) (*models.MediaAsset, error) {
	a, err := s.Find(id)
	if err != nil {
		return nil, err
	}
	update := map[string]any{}
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" || len(name) > 200 {
			return nil, fieldError("name", "Enter a name up to 200 characters.")
		}
		update["name"], a.Name = name, name
	}
	if in.FolderID != nil {
		if *in.FolderID == "" {
			update["folder_id"], a.FolderID = nil, nil
		} else {
			if ok, _ := facades.Orm().Query().Model(&models.MediaFolder{}).Where("id", *in.FolderID).Exists(); !ok {
				return nil, fieldError("folder_id", "That folder doesn't exist.")
			}
			update["folder_id"], a.FolderID = *in.FolderID, in.FolderID
		}
	}
	if len(update) > 0 {
		if _, err := facades.Orm().Query().Model(&models.MediaAsset{}).Where("id", id).Update(update); err != nil {
			return nil, err
		}
	}
	return a, nil
}

// Delete removes an asset unless an overlay or a file source uses it. The
// file is removed when no other asset shares its content.
func (s *MediaService) Delete(id string) error {
	a, err := s.Find(id)
	if err != nil {
		return err
	}
	if used, _ := facades.Orm().Query().Table("overlay_elements").
		Join("JOIN overlay_templates t ON t.id = overlay_elements.template_id AND t.deleted_at IS NULL").
		Where("overlay_elements.asset_id", id).Exists(); used {
		return &ConflictError{Message: "An overlay template uses this file. Remove it from the template first."}
	}
	if used, _ := facades.Orm().Query().Model(&models.Source{}).Where("file_path", a.StoragePath).Exists(); used {
		return &ConflictError{Message: "A source uses this file. Delete or change that source first."}
	}
	return facades.Orm().Transaction(func(tx orm.Query) error {
		if _, err := tx.Exec(`DELETE FROM media_assets WHERE id = ?`, id); err != nil {
			return err
		}
		var others int64
		_ = tx.Raw(`SELECT count(*) FROM media_assets WHERE sha256 = ?`, a.SHA256).Scan(&others)
		if others == 0 {
			_ = os.Remove(s.Abs(a.StoragePath))
		}
		if a.ThumbnailPath != nil {
			_ = os.Remove(s.Abs(*a.ThumbnailPath))
		}
		return nil
	})
}

// ---- folders

func (s *MediaService) CreateFolder(name string, parentID *string, ownerID string) (*models.MediaFolder, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 80 || strings.ContainsAny(name, "/\\") {
		return nil, fieldError("name", "Enter a folder name up to 80 characters, without slashes.")
	}
	if parentID != nil && *parentID == "" {
		parentID = nil
	}
	f := &models.MediaFolder{Model: models.Model{ID: models.NewID()}, Name: name, ParentID: parentID, OwnerID: OwnerFor(ownerID)}
	if err := facades.Orm().Query().Create(f); err != nil {
		if sqlitedb.IsUnique(err, "media_folders_name_unique") {
			return nil, fieldError("name", "A folder with this name already exists here.")
		}
		return nil, err
	}
	return f, nil
}

func (s *MediaService) RenameFolder(id, name string) error {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 80 || strings.ContainsAny(name, "/\\") {
		return fieldError("name", "Enter a folder name up to 80 characters, without slashes.")
	}
	res, err := facades.Orm().Query().Model(&models.MediaFolder{}).Where("id", id).Update("name", name)
	if err != nil {
		if sqlitedb.IsUnique(err, "media_folders_name_unique") {
			return fieldError("name", "A folder with this name already exists here.")
		}
		return err
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *MediaService) DeleteFolder(id string) error {
	if has, _ := facades.Orm().Query().Model(&models.MediaAsset{}).Where("folder_id", id).Where("deleted_at IS NULL").Exists(); has {
		return &ConflictError{Message: "Move or delete the files in this folder first."}
	}
	if has, _ := facades.Orm().Query().Model(&models.MediaFolder{}).Where("parent_id", id).Exists(); has {
		return &ConflictError{Message: "Delete the folders inside it first."}
	}
	_, err := facades.Orm().Query().Exec(`DELETE FROM media_folders WHERE id = ?`, id)
	return err
}

func AssetResource(a *models.MediaAsset) map[string]any {
	return map[string]any{
		"id": a.ID, "folder_id": a.FolderID, "kind": a.Kind, "name": a.Name, "original_filename": a.OriginalFilename,
		"mime_type": a.MimeType, "size_bytes": a.SizeBytes, "width": a.Width, "height": a.Height, "duration_ms": a.DurationMs,
		"metadata": a.Metadata, "status": a.Status, "error": a.Error, "has_thumbnail": a.ThumbnailPath != nil,
		"file_url": "/api/v1/media/" + a.ID + "/file", "thumbnail_url": "/api/v1/media/" + a.ID + "/thumbnail",
		"source_path": a.StoragePath, "created_at": a.CreatedAt, "updated_at": a.UpdatedAt,
	}
}

// TakeUpload hands a finished chunked upload to another feature (playlists)
// instead of the media library: the file moves to dest and the upload ends.
func (s *MediaService) TakeUpload(id, userID, dest string) (string, error) {
	up, err := s.loadUpload(id, userID)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(up.TempPath)
	if err != nil || info.Size() != up.Size {
		return "", &ConflictError{Message: "The upload is incomplete."}
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o750); err != nil {
		return "", err
	}
	if err := moveFile(up.TempPath, dest); err != nil {
		return "", err
	}
	facades.Cache().Forget("upload:" + id)
	return up.Filename, nil
}

// moveFile renames, or copies and removes when src and dest are on
// different filesystems (rename fails across mounts).
func moveFile(src, dest string) error {
	if err := os.Rename(src, dest); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o640)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		_ = os.Remove(dest)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(dest)
		return err
	}
	return os.Remove(src)
}
