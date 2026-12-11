package commands

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/goravel/framework/contracts/console"
	"github.com/goravel/framework/contracts/console/command"

	"streamly/app/services"
)

// ExportBackup writes the same encrypted full backup as Settings → Backup.
type ExportBackup struct{}

func (c *ExportBackup) Signature() string { return "streamly:export" }
func (c *ExportBackup) Description() string {
	return "Write an encrypted full backup of the panel (passphrase from STREAMLY_BACKUP_PASSPHRASE or asked)"
}
func (c *ExportBackup) Extend() command.Extend {
	return command.Extend{Category: "streamly", Flags: []command.Flag{
		&command.StringFlag{Name: "output", Usage: "File to write (default: streamly-backup-<time>.stbk)"},
		&command.BoolFlag{Name: "media", Usage: "Include media files"},
		&command.BoolFlag{Name: "iptv", Usage: "Include IPTV playlists (as their links)"},
	}}
}

func passphrase(ctx console.Context, confirm bool) (string, error) {
	if p := os.Getenv("STREAMLY_BACKUP_PASSPHRASE"); p != "" {
		return p, nil
	}
	p, err := ctx.Secret("Backup passphrase")
	if err != nil {
		return "", err
	}
	if confirm {
		again, err := ctx.Secret("Again")
		if err != nil {
			return "", err
		}
		if again != p {
			return "", errors.New("the passphrases don't match")
		}
	}
	return p, nil
}

func (c *ExportBackup) Handle(ctx console.Context) error {
	out := ctx.Option("output")
	if out == "" {
		out = "streamly-backup-" + time.Now().UTC().Format("20060102-150405") + ".stbk"
	}
	pass, err := passphrase(ctx, true)
	if err != nil {
		ctx.Error(err.Error())
		return err
	}
	f, err := os.OpenFile(out, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		ctx.Error(err.Error())
		return err
	}
	m, err := services.ExportBackup(f, pass, services.BackupOptions{Media: ctx.OptionBool("media"), IPTV: ctx.OptionBool("iptv")})
	cerr := f.Close()
	if err = errors.Join(err, cerr); err != nil {
		_ = os.Remove(out)
		ctx.Error("backup failed: " + err.Error())
		return err
	}
	abs, _ := filepath.Abs(out)
	ctx.Success(fmt.Sprintf("Backup written to %s (%d users, %d broadcasts, %d sources)", abs, m.Counts["users"], m.Counts["broadcasts"], m.Counts["sources"]))
	return nil
}

// RestoreBackup replaces the panel's data with a full backup.
type RestoreBackup struct{}

func (c *RestoreBackup) Signature() string { return "streamly:restore" }
func (c *RestoreBackup) Description() string {
	return "Replace everything in the panel with an encrypted full backup (keeps a copy of the current database)"
}
func (c *RestoreBackup) Extend() command.Extend {
	return command.Extend{Category: "streamly", Flags: []command.Flag{
		&command.StringFlag{Name: "file", Usage: "Backup file (.stbk)"},
		&command.BoolFlag{Name: "yes", Usage: "Don't ask for confirmation"},
	}}
}

func (c *RestoreBackup) Handle(ctx console.Context) error {
	file := ctx.Option("file")
	if file == "" {
		ctx.Error("--file is required")
		return errors.New("--file is required")
	}
	pass, err := passphrase(ctx, false)
	if err != nil {
		ctx.Error(err.Error())
		return err
	}
	m, err := services.CheckBackup(file, pass)
	if err != nil {
		ctx.Error(err.Error())
		return err
	}
	ctx.Info(fmt.Sprintf("Backup of %s (Streamly %s): %d users, %d broadcasts, %d sources, %d destinations",
		m.CreatedAt.Format(time.RFC1123), m.Version, m.Counts["users"], m.Counts["broadcasts"], m.Counts["sources"], m.Counts["destinations"]))
	if !ctx.OptionBool("yes") {
		if !ctx.Confirm("Replace everything in this panel with it?") {
			return errors.New("cancelled")
		}
	}
	st, err := services.RestoreBackup(file, pass)
	if err != nil {
		ctx.Error(err.Error())
		return err
	}
	ctx.Success("Restored. The previous database was kept at " + st.SafetyDB + ". Restart Streamly: systemctl restart streamly")
	return nil
}
