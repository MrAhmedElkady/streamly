package migrations

type M20261208000006CreateEnrollmentTokens struct{}

func (r *M20261208000006CreateEnrollmentTokens) Signature() string {
	return "20261208000006_create_enrollment_tokens"
}

func (r *M20261208000006CreateEnrollmentTokens) Up() error {
	return execAll(
		`CREATE TABLE server_enrollment_tokens (
			id                uuid PRIMARY KEY,
			token_hash        text NOT NULL UNIQUE,
			created_by        uuid REFERENCES users (id) ON DELETE SET NULL,
			expires_at        timestamptz NOT NULL,
			used_at           timestamptz,
			used_by_server_id uuid REFERENCES streaming_servers (id) ON DELETE SET NULL,
			created_at        timestamptz NOT NULL DEFAULT now()
		)`,
	)
}

func (r *M20261208000006CreateEnrollmentTokens) Down() error {
	return execAll(`DROP TABLE IF EXISTS server_enrollment_tokens`)
}
