package seeders

import (
	"errors"

	"github.com/spf13/cast"

	"streamly/app/authz"
	"streamly/app/facades"
	"streamly/app/services"
)

// DevOwnerSeeder creates a local development owner from DEV_OWNER_EMAIL and
// DEV_OWNER_PASSWORD. It does nothing outside APP_ENV=local or when the
// variables are unset; production owners are created with streamly:create-owner.
type DevOwnerSeeder struct{}

func (s *DevOwnerSeeder) Signature() string {
	return "DevOwnerSeeder"
}

func (s *DevOwnerSeeder) Run() error {
	if facades.Config().GetString("app.env") != "local" {
		return nil
	}
	email := cast.ToString(facades.Config().Env("DEV_OWNER_EMAIL", ""))
	password := cast.ToString(facades.Config().Env("DEV_OWNER_PASSWORD", ""))
	if email == "" || password == "" {
		return nil
	}
	_, err := services.NewUserService().Create(services.CreateUserInput{
		Name: "Dev Owner", Email: email, Password: password, Roles: []string{authz.RoleOwner},
	})
	if errors.Is(err, services.ErrEmailTaken) {
		return nil
	}
	return err
}
