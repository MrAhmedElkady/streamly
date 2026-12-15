package bootstrap

import (
	"github.com/goravel/framework/contracts/database/schema"

	"streamly/database/migrations"
)

func Migrations() []schema.Migration {
	return []schema.Migration{
		&migrations.M20210101000001CreateJobsTable{},
		&migrations.M20261208000001CreateSchema{},
		&migrations.M20261209000001CreateIPTVPlaylists{},
		&migrations.M20261210000001CreateAccounts{},
		&migrations.M20261211000001APITokenPrefix{},
		&migrations.M20261211000002PersonalNotificationChannels{},
		&migrations.M20261211000003CreateTelegramLinks{},
		&migrations.M20261211000004CreateTeams{},
		&migrations.M20261212000001ServerAgentVersion{},
		&migrations.M20261215000001ServerDescription{},
	}
}
