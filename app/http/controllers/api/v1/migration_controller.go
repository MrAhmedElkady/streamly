package v1

import (
	"strings"
	"time"

	"github.com/goravel/framework/contracts/http"

	"streamly/app/facades"
	"streamly/app/http/api"
	"streamly/app/services"
)

// MigrationController moves a whole panel to another server. The old
// server answers signed requests (MigrationPath, outside /api/v1: no session),
// the new one is driven from Settings → Backup.
type MigrationController struct{ audit *services.AuditService }

func NewMigrationController() *MigrationController {
	return &MigrationController{audit: services.NewAuditService()}
}

// ---- the old server

func (c *MigrationController) verify(ctx http.Context) (string, http.Response) {
	r := ctx.Request().Origin()
	pass, err := services.VerifyMigrationRequest(r.Header.Get("Authorization"), r.Method, r.URL.RequestURI())
	if err != nil {
		msg := "The migration key is wrong, expired or revoked. Make a new one on this server: Settings → Backup."
		if m := err.Error(); strings.Contains(m, "clocks") {
			msg = strings.TrimPrefix(m, "migration: not authorised: ")
			msg = strings.ToUpper(msg[:1]) + msg[1:] + "."
		}
		return "", api.Fail(ctx, http.StatusUnauthorized, api.CodeUnauthorized, msg)
	}
	return pass, nil
}

func (c *MigrationController) stream(ctx http.Context) {
	w := ctx.Response().Writer()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
}

// Hello says what this server has.
func (c *MigrationController) Hello(ctx http.Context) http.Response {
	pass, res := c.verify(ctx)
	if res != nil {
		return res
	}
	sum, err := services.MigrationHello()
	if err != nil {
		return fail(ctx, err)
	}
	c.stream(ctx)
	_ = services.MigrationSealJSON(ctx.Response().Writer(), pass, sum)
	return nil
}

// Backup sends everything as an encrypted backup.
func (c *MigrationController) Backup(ctx http.Context) http.Response {
	pass, res := c.verify(ctx)
	if res != nil {
		return res
	}
	media := ctx.Request().Query("media") == "1"
	c.stream(ctx)
	if err := services.MigrationExport(ctx.Response().Writer(), pass, media); err != nil {
		facades.Log().Error("migration export: " + err.Error())
		return nil
	}
	c.audit.Record(ctx, services.AuditEntry{ActorType: "system", Action: "migration.exported", SubjectType: "backup",
		Changes: map[string]any{"to": ctx.Request().Ip(), "media": media}})
	return nil
}

// Playlist sends one IPTV playlist as encrypted M3U.
func (c *MigrationController) Playlist(ctx http.Context) http.Response {
	pass, res := c.verify(ctx)
	if res != nil {
		return res
	}
	id := ctx.Request().Route("id")
	if _, err := services.Playlists().Find(id); err != nil {
		return fail(ctx, err)
	}
	c.stream(ctx)
	if err := services.MigrationPlaylistM3U(ctx.Request().Origin().Context(), id, pass, ctx.Response().Writer()); err != nil {
		facades.Log().Error("migration playlist " + id + ": " + err.Error())
	}
	return nil
}

// ---- keys (the old server) and the move (the new server), owner only

// CreateKey makes a key another server uses to copy this one (24 hours).
func (c *MigrationController) CreateKey(ctx http.Context) http.Response {
	k, err := services.CreateMigrationKey(userID(ctx))
	if err != nil {
		return fail(ctx, err)
	}
	c.audit.Record(ctx, services.AuditEntry{ActorID: userID(ctx), Action: "migration.key_created", SubjectType: "api_token"})
	return api.Data(ctx, http.StatusCreated, k)
}

type migrationRequest struct {
	Address string `json:"address"`
	Key     string `json:"key"`
	Media   *bool  `json:"media"`
	Confirm string `json:"confirm"`
}

// Connect checks the old server's address and key.
func (c *MigrationController) Connect(ctx http.Context) http.Response {
	var in migrationRequest
	if res, ok := bind(ctx, &in); !ok {
		return res
	}
	sum, err := services.MigrationConnect(ctx.Request().Origin().Context(), in.Address, in.Key)
	if err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusOK, sum)
}

// Start copies everything from the old server, replacing this one's data.
func (c *MigrationController) Start(ctx http.Context) http.Response {
	var in migrationRequest
	if res, ok := bind(ctx, &in); !ok {
		return res
	}
	if in.Confirm != "MOVE" {
		return api.Fail(ctx, http.StatusUnprocessableEntity, api.CodeValidation, "Type MOVE to confirm.")
	}
	media := in.Media == nil || *in.Media
	st, err := services.StartMigration(in.Address, in.Key, media)
	if err != nil {
		return fail(ctx, err)
	}
	c.audit.Record(ctx, services.AuditEntry{ActorID: userID(ctx), Action: "migration.started", SubjectType: "backup",
		Changes: map[string]any{"from": st.From, "media": media, "at": time.Now().UTC()}})
	return api.Data(ctx, http.StatusAccepted, st)
}

// Status of the last move. It's readable by the owner after signing in
// again, since the restore signs everyone out.
func (c *MigrationController) Status(ctx http.Context) http.Response {
	return api.Data(ctx, http.StatusOK, http.Json{"migration": services.MigrationState()})
}
