package migrations

// M20261211000002PersonalNotificationChannels makes notification channels
// belong to an account: customers get alerts about their own broadcasts;
// staff choose whether a channel covers every account or only their own.
// Existing channels go to account #1 and keep covering everything.
type M20261211000002PersonalNotificationChannels struct{}

func (r *M20261211000002PersonalNotificationChannels) Signature() string {
	return "20261211000002_personal_notification_channels"
}

func (r *M20261211000002PersonalNotificationChannels) Up() error {
	return execAll(
		`ALTER TABLE notification_channels ADD COLUMN owner_id text REFERENCES users (id) ON DELETE CASCADE`,
		`ALTER TABLE notification_channels ADD COLUMN all_accounts boolean NOT NULL DEFAULT false`,
		`UPDATE notification_channels SET all_accounts = true, owner_id = (SELECT u.id FROM users u JOIN user_roles ur ON ur.user_id = u.id
			JOIN roles ro ON ro.id = ur.role_id WHERE ro.name = 'owner' ORDER BY u.created_at LIMIT 1)`,
		`CREATE INDEX notification_channels_owner_index ON notification_channels (owner_id)`,
	)
}

func (r *M20261211000002PersonalNotificationChannels) Down() error { return nil }
