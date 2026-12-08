package bootstrap

import (
	"github.com/goravel/framework/contracts/database/schema"

	"streamly/database/migrations"
)

func Migrations() []schema.Migration {
	return []schema.Migration{
		&migrations.M20210101000001CreateJobsTable{},
		&migrations.M20261208000001CreateExtensions{},
		&migrations.M20261208000002CreateIdentityTables{},
		&migrations.M20261208000003CreateBroadcastCoreTables{},
		&migrations.M20261208000004CreateMediaAndOverlayTables{},
		&migrations.M20261208000005CreateOperationsTables{},
		&migrations.M20261208000006CreateEnrollmentTokens{},
		&migrations.M20261208000007AllowShutdownEndReason{},
	}
}
