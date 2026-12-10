package migrations

// M20261211000001APITokenPrefix stores the first characters of each API token
// so people can tell their tokens apart (the secret itself is only hashed).
type M20261211000001APITokenPrefix struct{}

func (r *M20261211000001APITokenPrefix) Signature() string {
	return "20261211000001_api_token_prefix"
}

func (r *M20261211000001APITokenPrefix) Up() error {
	return execAll(
		`ALTER TABLE api_tokens ADD COLUMN prefix text NOT NULL DEFAULT ''`,
		`CREATE INDEX api_tokens_hash_index ON api_tokens (token_hash) WHERE revoked_at IS NULL`,
	)
}

func (r *M20261211000001APITokenPrefix) Down() error {
	return nil
}
