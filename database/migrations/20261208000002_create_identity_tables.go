package migrations

type M20261208000002CreateIdentityTables struct{}

func (r *M20261208000002CreateIdentityTables) Signature() string {
	return "20261208000002_create_identity_tables"
}

func (r *M20261208000002CreateIdentityTables) Up() error {
	return execAll(
		`CREATE TABLE users (
			id            uuid PRIMARY KEY,
			name          text NOT NULL,
			email         citext NOT NULL,
			password      text NOT NULL,
			timezone      text NOT NULL DEFAULT 'UTC',
			preferences   jsonb NOT NULL DEFAULT '{}'::jsonb,
			last_login_at timestamptz,
			disabled_at   timestamptz,
			created_at    timestamptz NOT NULL DEFAULT now(),
			updated_at    timestamptz NOT NULL DEFAULT now(),
			deleted_at    timestamptz
		)`,
		`CREATE UNIQUE INDEX users_email_unique ON users (email) WHERE deleted_at IS NULL`,

		`CREATE TABLE roles (
			id          uuid PRIMARY KEY,
			name        text NOT NULL UNIQUE,
			description text NOT NULL DEFAULT '',
			is_system   boolean NOT NULL DEFAULT false,
			created_at  timestamptz NOT NULL DEFAULT now(),
			updated_at  timestamptz NOT NULL DEFAULT now()
		)`,
		`CREATE TABLE permissions (
			id          uuid PRIMARY KEY,
			key         text NOT NULL UNIQUE,
			description text NOT NULL DEFAULT '',
			created_at  timestamptz NOT NULL DEFAULT now(),
			updated_at  timestamptz NOT NULL DEFAULT now()
		)`,
		`CREATE TABLE role_permissions (
			role_id       uuid NOT NULL REFERENCES roles (id) ON DELETE CASCADE,
			permission_id uuid NOT NULL REFERENCES permissions (id) ON DELETE CASCADE,
			PRIMARY KEY (role_id, permission_id)
		)`,
		`CREATE TABLE user_roles (
			user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
			role_id uuid NOT NULL REFERENCES roles (id) ON DELETE CASCADE,
			PRIMARY KEY (user_id, role_id)
		)`,
		`CREATE INDEX user_roles_role_id_index ON user_roles (role_id)`,

		`CREATE TABLE api_tokens (
			id           uuid PRIMARY KEY,
			user_id      uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
			name         text NOT NULL,
			token_hash   text NOT NULL UNIQUE,
			abilities    jsonb NOT NULL DEFAULT '[]'::jsonb,
			last_used_at timestamptz,
			expires_at   timestamptz,
			revoked_at   timestamptz,
			created_at   timestamptz NOT NULL DEFAULT now(),
			updated_at   timestamptz NOT NULL DEFAULT now()
		)`,
		`CREATE INDEX api_tokens_user_id_index ON api_tokens (user_id)`,

		`CREATE TABLE audit_logs (
			id           uuid PRIMARY KEY,
			actor_type   text NOT NULL CHECK (actor_type IN ('user', 'api_token', 'node', 'system')),
			actor_id     uuid,
			action       text NOT NULL,
			subject_type text,
			subject_id   uuid,
			changes      jsonb NOT NULL DEFAULT '{}'::jsonb,
			ip           inet,
			user_agent   text,
			request_id   text,
			created_at   timestamptz NOT NULL DEFAULT now()
		)`,
		`CREATE INDEX audit_logs_subject_index ON audit_logs (subject_type, subject_id, created_at DESC)`,
		`CREATE INDEX audit_logs_actor_index ON audit_logs (actor_id, created_at DESC)`,
		`CREATE INDEX audit_logs_created_at_index ON audit_logs (created_at)`,

		`CREATE TABLE system_settings (
			key        text PRIMARY KEY,
			value      jsonb NOT NULL,
			updated_by uuid REFERENCES users (id) ON DELETE SET NULL,
			updated_at timestamptz NOT NULL DEFAULT now()
		)`,
	)
}

func (r *M20261208000002CreateIdentityTables) Down() error {
	return execAll(`DROP TABLE IF EXISTS system_settings, audit_logs, api_tokens, user_roles, role_permissions, permissions, roles, users`)
}
