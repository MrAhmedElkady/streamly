package commands

import (
	"errors"
	"os"

	"github.com/goravel/framework/contracts/console"
	"github.com/goravel/framework/contracts/console/command"

	"streamly/app/authz"
	"streamly/app/services"
)

type CreateOwner struct{}

func (c *CreateOwner) Signature() string {
	return "streamly:create-owner"
}

func (c *CreateOwner) Description() string {
	return "Create a user with the owner role (asks for the password, or reads STREAMLY_OWNER_PASSWORD)"
}

func (c *CreateOwner) Extend() command.Extend {
	return command.Extend{
		Category: "streamly",
		Flags: []command.Flag{
			&command.StringFlag{Name: "email", Usage: "Owner email address"},
			&command.StringFlag{Name: "name", Usage: "Display name"},
		},
	}
}

func (c *CreateOwner) Handle(ctx console.Context) error {
	email := ctx.Option("email")
	var err error
	if email == "" {
		if email, err = ctx.Ask("Email"); err != nil {
			return err
		}
	}
	name := ctx.Option("name")
	if name == "" {
		if name, err = ctx.Ask("Name", console.AskOption{Default: "Owner"}); err != nil {
			return err
		}
	}
	// Non-interactive installs pass the password in STREAMLY_OWNER_PASSWORD,
	// never as a flag (flags show up in `ps` and shell history).
	password := os.Getenv("STREAMLY_OWNER_PASSWORD")
	if password == "" {
		if password, err = ctx.Secret("Password (min 12 characters)"); err != nil {
			return err
		}
		confirm, err := ctx.Secret("Confirm password")
		if err != nil {
			return err
		}
		if password != confirm {
			ctx.Error("Passwords do not match")
			return errors.New("passwords do not match")
		}
	}

	user, err := services.NewUserService().Create(services.CreateUserInput{
		Name: name, Email: email, Password: password, Roles: []string{authz.RoleOwner},
	})
	if err != nil {
		ctx.Error(err.Error())
		return err
	}
	ctx.Success("Owner created: " + user.Email)
	return nil
}
