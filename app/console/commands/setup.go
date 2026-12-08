package commands

import (
	"fmt"

	"github.com/goravel/framework/contracts/console"
	"github.com/goravel/framework/contracts/console/command"
	"github.com/goravel/framework/contracts/database/schema"
	"github.com/goravel/framework/contracts/database/seeder"

	"streamly/app/facades"
)

// Setup migrates the database and runs the system seeders, and — unlike the
// built-in `migrate` and `db:seed`, which print errors but exit 0 — fails
// with a non-zero exit code when anything goes wrong. install.sh, the Docker
// entrypoint and CI rely on that.
type Setup struct {
	Migrations []schema.Migration
	Seeders    []seeder.Seeder
}

func (c *Setup) Signature() string { return "streamly:setup" }

func (c *Setup) Description() string {
	return "Migrate the database and seed roles and encoding profiles (fails loudly)"
}

func (c *Setup) Extend() command.Extend { return command.Extend{Category: "streamly"} }

func (c *Setup) Handle(ctx console.Context) error {
	// The database must open at all (wrong DB_KEY, unreadable file…).
	if _, err := facades.Orm().Query().Exec("SELECT 1"); err != nil {
		return fail(ctx, "cannot open the database (wrong DB_KEY, or a file created with another key?)", err)
	}
	if err := facades.Artisan().Call("migrate"); err != nil {
		return fail(ctx, "migration failed", err)
	}
	// `migrate` reports its own errors but does not return them: check that
	// every migration is recorded.
	var done []string
	if err := facades.Orm().Query().Raw(`SELECT migration FROM migrations`).Scan(&done); err != nil {
		return fail(ctx, "migration failed", err)
	}
	applied := make(map[string]bool, len(done))
	for _, m := range done {
		applied[m] = true
	}
	for _, m := range c.Migrations {
		if !applied[m.Signature()] {
			return fail(ctx, "migration failed", fmt.Errorf("%s was not applied", m.Signature()))
		}
	}
	if err := facades.Seeder().Call(c.Seeders); err != nil {
		return fail(ctx, "seeding failed", err)
	}
	ctx.Success(fmt.Sprintf("Database ready: %d migrations, %d seeders", len(c.Migrations), len(c.Seeders)))
	return nil
}

func fail(ctx console.Context, what string, err error) error {
	ctx.Error(what + ": " + err.Error())
	return fmt.Errorf("%s: %w", what, err)
}
