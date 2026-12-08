package bootstrap

import (
	"github.com/goravel/framework/contracts/database/seeder"

	"streamly/database/seeders"
)

func Seeders() []seeder.Seeder {
	return []seeder.Seeder{
		&seeders.DatabaseSeeder{},
		&seeders.RolesAndPermissionsSeeder{},
		&seeders.DevOwnerSeeder{},
		&seeders.EncodingProfilesSeeder{},
	}
}
