package migrations

// M20261211000003CreateTelegramLinks stores which Telegram chats are linked
// to which Streamly account (for the Streamly bot).
type M20261211000003CreateTelegramLinks struct{}

func (r *M20261211000003CreateTelegramLinks) Signature() string {
	return "20261211000003_create_telegram_links"
}

func (r *M20261211000003CreateTelegramLinks) Up() error {
	return execAll(
		`CREATE TABLE telegram_links (
			id         text PRIMARY KEY,
			user_id    text NOT NULL REFERENCES users (id) ON DELETE CASCADE,
			chat_id    integer NOT NULL UNIQUE,
			username   text NOT NULL DEFAULT '',
			first_name text NOT NULL DEFAULT '',
			created_at datetime NOT NULL DEFAULT `+ts+`,
			updated_at datetime NOT NULL DEFAULT `+ts+`
		)`,
		`CREATE INDEX telegram_links_user_index ON telegram_links (user_id)`,
	)
}

func (r *M20261211000003CreateTelegramLinks) Down() error {
	return execAll(`DROP TABLE IF EXISTS telegram_links`)
}
