package migrations

// M20261211000004CreateTeams lets an account have a team: every user belongs
// to one account (users.account_id = the account holder's user id). Data is
// owned by the account, so a team shares it; each member keeps their own
// role, login, alerts and API tokens.
type M20261211000004CreateTeams struct{}

func (r *M20261211000004CreateTeams) Signature() string {
	return "20261211000004_create_teams"
}

func (r *M20261211000004CreateTeams) Up() error {
	return execAll(
		`ALTER TABLE users ADD COLUMN account_id text`,
		// Owners and customers hold their own account; staff (admin, operator,
		// viewer) were account #1's team.
		`UPDATE users SET account_id = id`,
		`UPDATE users SET account_id = (SELECT u.id FROM users u JOIN user_roles ur ON ur.user_id = u.id
			JOIN roles ro ON ro.id = ur.role_id WHERE ro.name = 'owner' ORDER BY u.created_at LIMIT 1)
		 WHERE id IN (SELECT ur.user_id FROM user_roles ur JOIN roles ro ON ro.id = ur.role_id WHERE ro.name IN ('admin', 'operator', 'viewer'))
		   AND EXISTS (SELECT 1 FROM user_roles ur JOIN roles ro ON ro.id = ur.role_id WHERE ro.name = 'owner')`,
		`CREATE INDEX users_account_index ON users (account_id)`,
		`ALTER TABLE plans ADD COLUMN max_members integer NOT NULL DEFAULT 0`,
	)
}

func (r *M20261211000004CreateTeams) Down() error { return nil }
