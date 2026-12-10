package migrations

// M20261210000001CreateAccounts makes Streamly multi-account: every
// customer-owned row gets an owner_id, users get a plan with limits, and the
// data that already exists belongs to the first owner (account #1).
type M20261210000001CreateAccounts struct{}

func (r *M20261210000001CreateAccounts) Signature() string {
	return "20261210000001_create_accounts"
}

// OwnedTables hold customer data; every query on them is scoped by owner_id.
var OwnedTables = []string{"sources", "destinations", "broadcasts", "media_folders", "media_assets",
	"overlay_templates", "playlists", "iptv_playlists", "notifications"}

func (r *M20261210000001CreateAccounts) Up() error {
	stmts := []string{
		`CREATE TABLE plans (
			id                   text PRIMARY KEY,
			name                 text NOT NULL,
			description          text NOT NULL DEFAULT '',
			max_live_broadcasts  integer NOT NULL DEFAULT 0,
			max_broadcasts       integer NOT NULL DEFAULT 0,
			max_sources          integer NOT NULL DEFAULT 0,
			max_destinations     integer NOT NULL DEFAULT 0,
			max_storage_mb       integer NOT NULL DEFAULT 0,
			max_height           integer NOT NULL DEFAULT 0,
			max_bitrate_kbps     integer NOT NULL DEFAULT 0,
			duration_days        integer NOT NULL DEFAULT 0,
			created_at           datetime NOT NULL DEFAULT ` + ts + `,
			updated_at           datetime NOT NULL DEFAULT ` + ts + `
		)`,
		`CREATE UNIQUE INDEX plans_name_unique ON plans (lower(name))`,
		`ALTER TABLE users ADD COLUMN plan_id text REFERENCES plans (id) ON DELETE SET NULL`,
		`ALTER TABLE users ADD COLUMN expires_at datetime`,
		`ALTER TABLE users ADD COLUMN created_by text`,
		`ALTER TABLE users ADD COLUMN notes text NOT NULL DEFAULT ''`,
	}
	for _, t := range OwnedTables {
		stmts = append(stmts,
			`ALTER TABLE `+t+` ADD COLUMN owner_id text REFERENCES users (id) ON DELETE CASCADE`,
			`UPDATE `+t+` SET owner_id = (SELECT u.id FROM users u JOIN user_roles ur ON ur.user_id = u.id
				JOIN roles ro ON ro.id = ur.role_id WHERE ro.name = 'owner' ORDER BY u.created_at LIMIT 1)`,
			`CREATE INDEX `+t+`_owner_index ON `+t+` (owner_id)`,
		)
	}
	// System notifications (servers, host) stay without an owner: only staff see them.
	stmts = append(stmts, `UPDATE notifications SET owner_id = NULL WHERE type LIKE 'server.%' OR type LIKE 'host.%'`)
	// Folder names are unique per account now.
	stmts = append(stmts,
		`DROP INDEX media_folders_name_unique`,
		`CREATE UNIQUE INDEX media_folders_name_unique ON media_folders (COALESCE(owner_id, ''), COALESCE(parent_id, ''), lower(name)) WHERE deleted_at IS NULL`,
	)
	return execAll(stmts...)
}

func (r *M20261210000001CreateAccounts) Down() error {
	return execAll(`DROP TABLE IF EXISTS plans`)
}
