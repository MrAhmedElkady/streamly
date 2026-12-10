package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/goravel/framework/contracts/database/orm"

	"streamly/app/facades"
	"streamly/app/models"
	"streamly/app/platform"
	"streamly/internal/ffmpeg"
	"streamly/internal/overlay"
	"streamly/internal/sqlitedb"
)

type OverlayService struct{ p *platform.Platform }

func Overlays() *OverlayService { return &OverlayService{p: platform.Get()} }

type TemplateInput struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Scene       *overlay.Scene `json:"scene"`
	Account     Account        `json:"-"` // images must be theirs; unset = system
}

// checkerFor is assetChecker limited to the account's images.
func (s *OverlayService) checkerFor(acc Account) func(string) error {
	return func(id string) error {
		if acc.UserID != "" && !acc.Owns("media_assets", id) {
			return errors.New("the chosen image no longer exists")
		}
		return s.assetChecker(id)
	}
}

func (s *OverlayService) assetChecker(id string) error {
	var a models.MediaAsset
	if err := facades.Orm().Query().Where("id", id).Where("deleted_at IS NULL").First(&a); err != nil || a.ID == "" {
		return errors.New("the chosen image no longer exists")
	}
	if a.Kind != "image" {
		return errors.New("only images can be used here")
	}
	return nil
}

func fontChecker(id string) ([]string, bool) { return FontScripts(id) }

func (s *OverlayService) Find(id string) (*models.OverlayTemplate, error) {
	var t models.OverlayTemplate
	if err := facades.Orm().Query().With("Elements").Where("id", id).First(&t); err != nil || t.ID == "" {
		return nil, ErrNotFound
	}
	return &t, nil
}

// Scene rebuilds the editable scene from stored rows.
func SceneOf(t *models.OverlayTemplate) *overlay.Scene {
	sc := &overlay.Scene{Version: overlay.SchemaVersion, Canvas: t.Canvas, Elements: []overlay.Element{}}
	for _, e := range t.Elements {
		sc.Elements = append(sc.Elements, overlay.Element{
			ID: e.ID, Type: overlay.ElementType(e.Type), Name: e.Name, X: e.X, Y: e.Y, Width: e.Width, Height: e.Height,
			Rotation: e.Rotation, Opacity: e.Opacity, Visible: e.Visible, Locked: e.Locked, Z: e.ZIndex, AssetID: e.AssetID,
			Props: e.Props, Timeline: e.Timeline,
		})
	}
	sortElements(sc)
	return sc
}

func sortElements(sc *overlay.Scene) {
	els := sc.Elements
	for i := 1; i < len(els); i++ {
		for j := i; j > 0 && els[j].Z < els[j-1].Z; j-- {
			els[j], els[j-1] = els[j-1], els[j]
		}
	}
}

func (s *OverlayService) validate(in *TemplateInput) error {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 120 {
		return fieldError("name", "Enter a name up to 120 characters.")
	}
	if len(in.Description) > 1000 {
		return fieldError("description", "Keep the description under 1000 characters.")
	}
	if in.Scene == nil {
		return fieldError("scene", "The overlay is missing.")
	}
	for i := range in.Scene.Elements {
		if _, err := uuid.Parse(in.Scene.Elements[i].ID); err != nil {
			return fieldError("scene", "Element ids must be UUIDs.")
		}
	}
	if err := overlay.Validate(in.Scene, s.checkerFor(in.Account), fontChecker); err != nil {
		return fieldError("scene", strings.TrimPrefix(err.Error(), overlay.ErrInvalidScene.Error()+": "))
	}
	return nil
}

func (s *OverlayService) Create(in TemplateInput, userID string) (*models.OverlayTemplate, error) {
	if in.Scene == nil {
		in.Scene = &overlay.Scene{Version: overlay.SchemaVersion, Canvas: overlay.Canvas{Width: 1920, Height: 1080}, Elements: []overlay.Element{}}
	}
	if err := s.validate(&in); err != nil {
		return nil, err
	}
	t := &models.OverlayTemplate{Model: models.Model{ID: models.NewID()}, Name: in.Name, Description: in.Description,
		Canvas: in.Scene.Canvas, SchemaVersion: overlay.SchemaVersion, CreatedBy: &userID, OwnerID: OwnerFor(userID)}
	err := facades.Orm().Transaction(func(tx orm.Query) error {
		if err := tx.Create(t); err != nil {
			return err
		}
		return s.replaceElements(tx, t.ID, in.Scene)
	})
	if err != nil {
		return nil, err
	}
	return s.Find(t.ID)
}

func (s *OverlayService) Save(id string, in TemplateInput) (*models.OverlayTemplate, error) {
	if err := s.validate(&in); err != nil {
		return nil, err
	}
	err := facades.Orm().Transaction(func(tx orm.Query) error {
		var t models.OverlayTemplate
		if err := tx.LockForUpdate().Where("id", id).First(&t); err != nil || t.ID == "" {
			return ErrNotFound
		}
		canvas, _ := json.Marshal(in.Scene.Canvas)
		if _, err := tx.Exec(`UPDATE overlay_templates SET name = ?, description = ?, canvas = ?, updated_at = now() WHERE id = ?`,
			in.Name, in.Description, string(canvas), id); err != nil {
			return err
		}
		return s.replaceElements(tx, id, in.Scene)
	})
	if err != nil {
		return nil, err
	}
	return s.Find(id)
}

func (s *OverlayService) replaceElements(tx orm.Query, templateID string, sc *overlay.Scene) error {
	if _, err := tx.Exec(`DELETE FROM overlay_elements WHERE template_id = ?`, templateID); err != nil {
		return err
	}
	for i, e := range sc.Elements {
		var tl any
		if e.Timeline != nil {
			b, _ := json.Marshal(e.Timeline)
			tl = string(b)
		}
		props := string(e.Props)
		if props == "" {
			props = "{}"
		}
		if _, err := tx.Exec(`INSERT INTO overlay_elements (id, template_id, type, name, z_index, x, y, width, height, rotation, opacity,
			visible, locked, asset_id, props, timeline) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			e.ID, templateID, string(e.Type), e.Name, i, e.X, e.Y, e.Width, e.Height, e.Rotation, e.Opacity, e.Visible, e.Locked,
			e.AssetID, props, tl); err != nil {
			if sqlitedb.IsUnique(err, "overlay_elements.id") {
				return &ConflictError{Message: "An element id is already used by another template. Reload the editor and try again."}
			}
			return err
		}
	}
	return nil
}

func (s *OverlayService) Duplicate(id, userID string) (*models.OverlayTemplate, error) {
	t, err := s.Find(id)
	if err != nil {
		return nil, err
	}
	sc := SceneOf(t)
	for i := range sc.Elements {
		sc.Elements[i].ID = models.NewID()
	}
	return s.Create(TemplateInput{Name: truncate(t.Name+" (copy)", 120), Description: t.Description, Scene: sc}, userID)
}

func (s *OverlayService) Delete(id string) error {
	if used, _ := facades.Orm().Query().Model(&models.Broadcast{}).Where("overlay_template_id", id).Exists(); used {
		return &ConflictError{Message: "A broadcast uses this overlay. Remove it from those broadcasts first."}
	}
	t, err := s.Find(id)
	if err != nil {
		return err
	}
	return facades.Orm().Transaction(func(tx orm.Query) error {
		if _, err := tx.Exec(`DELETE FROM overlay_elements WHERE template_id = ?`, id); err != nil {
			return err
		}
		_, err := tx.Delete(t)
		return err
	})
}

// compileOptions resolves assets and fonts for the compiler.
func (s *OverlayService) compileOptions(dir string, fps int) overlay.CompileOptions {
	m := Media()
	return overlay.CompileOptions{
		Dir: dir, FPS: fps, Start: time.Now(),
		Font: FontPath,
		Asset: func(id string) (overlay.Asset, error) {
			a, err := m.Find(id)
			if err != nil {
				return overlay.Asset{}, fmt.Errorf("%w: image %s no longer exists", overlay.ErrInvalidScene, id)
			}
			return overlay.Asset{Path: m.Abs(a.StoragePath)}, nil
		},
	}
}

// Compile validates and compiles a template into dir.
func (s *OverlayService) Compile(templateID, dir string, fps int) (*overlay.Compiled, error) {
	return s.CompileFor(context.Background(), templateID, CompileTarget{Dir: dir, FPS: fps})
}

// CompileTarget says how a template is compiled for a broadcast.
type CompileTarget struct {
	Dir       string
	StaticDir string // where the fixed-layer PNGs go (default Dir)
	FPS       int
	// Height of the output: a taller canvas is composited at this height
	// directly (0 = canvas size).
	Height int
	// Static renders fixed layers into PNGs that can be swapped on air
	// (local broadcasts only: agents get plain filter graphs).
	Static bool
	Start  time.Time
	Keep   []int // segments of the running version (live updates)
}

// CompileFor compiles a template and, in Static mode, renders its fixed
// layers.
func (s *OverlayService) CompileFor(ctx context.Context, templateID string, t CompileTarget) (*overlay.Compiled, error) {
	tpl, err := s.Find(templateID)
	if err != nil {
		return nil, err
	}
	sc := SceneOf(tpl)
	if err := overlay.Validate(sc, s.assetChecker, fontChecker); err != nil {
		return nil, fmt.Errorf("overlay %q: %w", tpl.Name, err)
	}
	if t.Height > 0 && t.Height < sc.Canvas.Height {
		sc = overlay.ScaleScene(sc, float64(t.Height)/float64(sc.Canvas.Height))
	}
	opt := s.compileOptions(t.Dir, t.FPS)
	opt.Static, opt.StaticDir, opt.Keep = t.Static, t.StaticDir, t.Keep
	if !t.Start.IsZero() {
		opt.Start = t.Start
	}
	c, err := overlay.Compile(sc, opt)
	if err != nil {
		return nil, err
	}
	for _, sl := range c.Static {
		if err := s.RenderStatic(ctx, sl, sl.Path); err != nil {
			return nil, err
		}
	}
	return c, nil
}

// RenderStatic renders a fixed layer to dest atomically: a running FFmpeg
// never reads a half-written PNG.
func (s *OverlayService) RenderStatic(ctx context.Context, sl overlay.StaticLayer, dest string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	tmp := strings.TrimSuffix(dest, ".png") + ".tmp.png"
	cmd := exec.CommandContext(ctx, s.p.FFmpegPath, overlay.RenderArgs(sl, tmp)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("render overlay layer: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return os.Rename(tmp, dest)
}

// Preview renders one frame of a scene over a source (or a test pattern).
func (s *OverlayService) Preview(ctx context.Context, acc Account, sc *overlay.Scene, sourceID string, atMs int64) ([]byte, error) {
	if sc != nil {
		if err := overlay.Validate(sc, s.checkerFor(acc), fontChecker); err != nil {
			return nil, fieldError("scene", strings.TrimPrefix(err.Error(), overlay.ErrInvalidScene.Error()+": "))
		}
	}
	dir, err := os.MkdirTemp("", "streamly-preview-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)

	width, height := 1920, 1080
	graph := ""
	var extra []ffmpeg.ExtraInput
	env := os.Environ()
	if sc != nil {
		width, height = sc.Canvas.Width, sc.Canvas.Height
		c, err := overlay.Compile(sc, s.compileOptions(dir, 25))
		if err != nil {
			return nil, err
		}
		graph, extra = c.Graph, c.Inputs
		if c.TZ != "" {
			env = withEnv(env, "TZ", c.TZ)
		}
	}
	var input *ffmpeg.InputSpec
	if sourceID != "" {
		src, err := Sources().Find(sourceID)
		if err != nil {
			return nil, err
		}
		in, err := Sources().Input(src)
		if err != nil {
			return nil, &ConflictError{Message: "That source can't be read: " + err.Error()}
		}
		release, err := IPTVGuard().Acquire(in.URL, ConnPreview, "snapshot:"+src.ID, src.Name, nil)
		if err != nil {
			return nil, err
		}
		defer release()
		input = &in
		proxyEnv, err := s.p.FFmpegEnv()
		if err != nil {
			return nil, err
		}
		env = proxyEnv
		if sc != nil {
			if c := strings.TrimSpace(os.Getenv("TZ")); c != "" {
				env = withEnv(env, "TZ", c)
			}
		}
	}
	out := filepath.Join(dir, "frame.png")
	args, err := ffmpeg.BuildSnapshotArgs(input, width, height, graph, extra, float64(atMs)/1000, out)
	if err != nil {
		return nil, err
	}
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	_, stderr, err := ffmpeg.ExecRunner{}.Run(cctx, env, s.p.FFmpegPath, args...)
	if err != nil {
		msg := strings.TrimSpace(string(stderr))
		if lines := strings.Split(msg, "\n"); len(lines) > 0 {
			msg = lines[len(lines)-1]
		}
		return nil, &ConflictError{Message: "FFmpeg couldn't render the preview: " + ffmpeg.NewClassifier().Redact(msg)}
	}
	return os.ReadFile(out)
}

func withEnv(env []string, key, value string) []string {
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		if !strings.HasPrefix(kv, key+"=") {
			out = append(out, kv)
		}
	}
	return append(out, key+"="+value)
}

func TemplateResource(t *models.OverlayTemplate, withScene bool) map[string]any {
	res := map[string]any{"id": t.ID, "name": t.Name, "description": t.Description, "canvas": t.Canvas,
		"element_count": len(t.Elements), "created_at": t.CreatedAt, "updated_at": t.UpdatedAt}
	if withScene {
		res["scene"] = SceneOf(t)
	}
	return res
}
