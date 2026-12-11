package v1

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/goravel/framework/contracts/http"
	"github.com/spf13/cast"

	"streamly/app/facades"
	"streamly/app/http/api"
	"streamly/app/services"
)

// BackupController: full encrypted backups (owner).
type BackupController struct{ audit *services.AuditService }

func NewBackupController() *BackupController {
	return &BackupController{audit: services.NewAuditService()}
}

// Export streams the backup as a download. It takes a form post (with
// _token) so the browser saves it directly, however big.
func (c *BackupController) Export(ctx http.Context) http.Response {
	pass := ctx.Request().Input("passphrase")
	opts := services.BackupOptions{Media: cast.ToBool(ctx.Request().Input("media")), IPTV: cast.ToBool(ctx.Request().Input("iptv"))}
	if len(pass) < 10 {
		return api.Fail(ctx, http.StatusUnprocessableEntity, api.CodeValidation, "Use a passphrase of at least 10 characters.")
	}
	name := fmt.Sprintf("streamly-backup-%s.stbk", time.Now().UTC().Format("20060102-1504"))
	w := ctx.Response().Writer()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	m, err := services.ExportBackup(w, pass, opts)
	if err != nil {
		// Headers are gone: the file ends without its final chunk, which a
		// restore reports as incomplete.
		facades.Log().Error("backup export: " + err.Error())
		return nil
	}
	c.audit.Record(ctx, services.AuditEntry{ActorID: userID(ctx), Action: "backup.exported", SubjectType: "backup",
		Changes: map[string]any{"media": opts.Media, "iptv": opts.IPTV, "counts": m.Counts}})
	return nil
}

func pendingKey(uid string) string { return "backup-pending:" + uid }

type backupFileRequest struct {
	UploadID   string `json:"upload_id"`
	Passphrase string `json:"passphrase"`
	Confirm    string `json:"confirm"`
}

// Check takes an uploaded backup (chunked upload) and reads its summary.
func (c *BackupController) Check(ctx http.Context) http.Response {
	var in backupFileRequest
	if res, ok := bind(ctx, &in); !ok {
		return res
	}
	dir := filepath.Join(services.BackupDir(), "uploads")
	path := filepath.Join(dir, filepath.Base(in.UploadID)+".stbk")
	if in.UploadID != "" {
		if _, err := services.Media().TakeUpload(in.UploadID, userID(ctx), path); err != nil {
			return fail(ctx, err)
		}
		_ = os.Chmod(path, 0o600)
		_ = facades.Cache().Put(pendingKey(userID(ctx)), path, 2*time.Hour)
	} else if p, _ := facades.Cache().Get(pendingKey(userID(ctx))).(string); p != "" {
		path = p
	} else {
		return api.Fail(ctx, http.StatusUnprocessableEntity, api.CodeValidation, "Upload the backup file first.")
	}
	m, err := services.CheckBackup(path, in.Passphrase)
	if err != nil {
		return fail(ctx, err)
	}
	return api.Data(ctx, http.StatusOK, m)
}

// Restore replaces everything with the checked backup, in the background.
func (c *BackupController) Restore(ctx http.Context) http.Response {
	var in backupFileRequest
	if res, ok := bind(ctx, &in); !ok {
		return res
	}
	if in.Confirm != "RESTORE" {
		return api.Fail(ctx, http.StatusUnprocessableEntity, api.CodeValidation, `Type RESTORE to confirm.`)
	}
	path, _ := facades.Cache().Get(pendingKey(userID(ctx))).(string)
	if path == "" {
		return api.Fail(ctx, http.StatusUnprocessableEntity, api.CodeValidation, "Upload and check the backup first.")
	}
	if _, err := services.CheckBackup(path, in.Passphrase); err != nil {
		return fail(ctx, err)
	}
	if st := services.RestoreState(); st != nil && st.State == "running" {
		return api.Fail(ctx, http.StatusConflict, api.CodeConflict, "A restore is already running.")
	}
	uid := userID(ctx)
	c.audit.Record(ctx, services.AuditEntry{ActorID: uid, Action: "backup.restore_started", SubjectType: "backup"})
	services.MarkRestoreRunning()
	go func() {
		st, err := services.RestoreBackup(path, in.Passphrase)
		if err != nil {
			now := time.Now().UTC()
			services.SetRestoreFailed(err, now)
			facades.Log().Error("backup restore: " + err.Error())
			return
		}
		_ = os.Remove(path)
		services.NewAuditService().Record(nil, services.AuditEntry{ActorType: "system", Action: "backup.restored", SubjectType: "backup",
			Changes: map[string]any{"counts": st.Counts, "safety_copy": st.SafetyDB}})
	}()
	return api.Data(ctx, http.StatusAccepted, services.RestoreState())
}

// Status of the last restore (public to the owner; a restore signs everyone
// out, so the panel reads it again after signing in).
func (c *BackupController) Status(ctx http.Context) http.Response {
	return api.Data(ctx, http.StatusOK, http.Json{"restore": services.RestoreState()})
}
