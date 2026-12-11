package bootstrap

import (
	"github.com/goravel/framework/contracts/console"
	"github.com/goravel/framework/contracts/database/seeder"

	"streamly/app/console/commands"
	"streamly/database/seeders"
)

func Commands() []console.Command {
	return []console.Command{
		&commands.CreateOwner{},
		&commands.Backup{}, &commands.ExportBackup{}, &commands.RestoreBackup{},
		// System seeders only: the dev owner seeder is for `db:seed` in development.
		&commands.Setup{Migrations: Migrations(), Seeders: []seeder.Seeder{
			&seeders.RolesAndPermissionsSeeder{}, &seeders.EncodingProfilesSeeder{},
		}},
	}
}
