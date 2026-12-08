package seeders

import (
	"github.com/goravel/framework/contracts/database/seeder"

	"streamly/app/facades"
)

type DatabaseSeeder struct{}

func (s *DatabaseSeeder) Signature() string {
	return "DatabaseSeeder"
}

func (s *DatabaseSeeder) Run() error {
	return facades.Seeder().Call([]seeder.Seeder{
		&RolesAndPermissionsSeeder{},
		&EncodingProfilesSeeder{},
		&DevOwnerSeeder{},
	})
}
