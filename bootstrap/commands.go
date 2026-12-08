package bootstrap

import (
	"github.com/goravel/framework/contracts/console"

	"streamly/app/console/commands"
)

func Commands() []console.Command {
	return []console.Command{
		&commands.CreateOwner{},
		&commands.Backup{},
	}
}
