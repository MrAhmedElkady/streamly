package migrations

// M20261209000001CreateIPTVPlaylists adds saved IPTV playlists. Their channels
// live in one encrypted SQLite file per playlist (storage/iptv), so a
// list of millions of entries never bloats the main database.
type M20261209000001CreateIPTVPlaylists struct{}

func (r *M20261209000001CreateIPTVPlaylists) Signature() string {
	return "20261209000001_create_iptv_playlists"
}

func (r *M20261209000001CreateIPTVPlaylists) Up() error {
	return execAll(
		`CREATE TABLE iptv_playlists (
			id            text PRIMARY KEY,
			name          text NOT NULL,
			origin        text NOT NULL DEFAULT 'url',
			url           text NOT NULL DEFAULT '',
			user_agent    text NOT NULL DEFAULT '',
			status        text NOT NULL DEFAULT 'pending',
			error         text,
			bytes         integer NOT NULL DEFAULT 0,
			total_bytes   integer NOT NULL DEFAULT 0,
			channel_count integer NOT NULL DEFAULT 0,
			group_count   integer NOT NULL DEFAULT 0,
			created_by    text REFERENCES users (id) ON DELETE SET NULL,
			refreshed_at  datetime,
			created_at    datetime NOT NULL DEFAULT ` + ts + `,
			updated_at    datetime NOT NULL DEFAULT ` + ts + `
		)`,
	)
}

func (r *M20261209000001CreateIPTVPlaylists) Down() error {
	return execAll(`DROP TABLE IF EXISTS iptv_playlists`)
}
