package commands

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/goravel/framework/contracts/console"
	"github.com/goravel/framework/contracts/console/command"

	"streamly/app/facades"
	"streamly/internal/sqlitedb"
)

// Backup writes a consistent copy of the live database with VACUUM INTO.
// Streamly keeps running. The copy is encrypted with the same DB_KEY.
type Backup struct{}

func (c *Backup) Signature() string { return "streamly:backup" }

func (c *Backup) Description() string {
	return "Write a consistent, encrypted copy of the database (safe while Streamly runs)"
}

func (c *Backup) Extend() command.Extend {
	return command.Extend{
		Category: "streamly",
		Flags: []command.Flag{
			&command.StringFlag{Name: "output", Usage: "File to write (default: storage/backups/streamly-<time>.db)"},
		},
	}
}

func (c *Backup) Handle(ctx console.Context) error {
	out := ctx.Option("output")
	if out == "" {
		out = filepath.Join("storage", "backups", "streamly-"+time.Now().UTC().Format("20060102-150405")+".db")
	}
	abs, err := filepath.Abs(out)
	if err != nil {
		return err
	}
	if _, err := os.Stat(abs); err == nil {
		ctx.Error(abs + " already exists")
		return fmt.Errorf("%s already exists", abs)
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o750); err != nil {
		return err
	}
	key := facades.Config().GetString("DB_KEY", "")
	if _, err := facades.Orm().Query().Exec(`VACUUM INTO ?`, sqlitedb.BackupURI(abs, key)); err != nil {
		ctx.Error("backup failed: " + err.Error())
		return err
	}
	_ = os.Chmod(abs, 0o600)
	ctx.Success("Backup written to " + abs)
	return nil
}
