package migrations

type M20261208000003CreateBroadcastCoreTables struct{}

func (r *M20261208000003CreateBroadcastCoreTables) Signature() string {
	return "20261208000003_create_broadcast_core_tables"
}

func (r *M20261208000003CreateBroadcastCoreTables) Up() error {
	return execAll(
		`CREATE TABLE streaming_servers (
			id                  uuid PRIMARY KEY,
			name                text NOT NULL,
			kind                text NOT NULL CHECK (kind IN ('local', 'remote')),
			hostname            text NOT NULL DEFAULT '',
			ip_address          inet,
			os                  text NOT NULL DEFAULT '',
			arch                text NOT NULL DEFAULT '',
			go_version          text NOT NULL DEFAULT '',
			ffmpeg_version      text NOT NULL DEFAULT '',
			cpu_model           text NOT NULL DEFAULT '',
			cpu_cores           integer NOT NULL DEFAULT 0,
			ram_total_bytes     bigint NOT NULL DEFAULT 0,
			disk_total_bytes    bigint NOT NULL DEFAULT 0,
			capabilities        jsonb NOT NULL DEFAULT '{}'::jsonb,
			public_key          bytea,
			status              text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'online', 'degraded', 'offline', 'disabled')),
			max_concurrent_runs integer NOT NULL DEFAULT 10,
			labels              jsonb NOT NULL DEFAULT '{}'::jsonb,
			last_heartbeat_at   timestamptz,
			created_at          timestamptz NOT NULL DEFAULT now(),
			updated_at          timestamptz NOT NULL DEFAULT now(),
			deleted_at          timestamptz
		)`,
		`CREATE UNIQUE INDEX streaming_servers_name_unique ON streaming_servers (name) WHERE deleted_at IS NULL`,
		`CREATE UNIQUE INDEX streaming_servers_one_local ON streaming_servers (kind) WHERE kind = 'local' AND deleted_at IS NULL`,

		`CREATE TABLE encoding_profiles (
			id         uuid PRIMARY KEY,
			name       text NOT NULL,
			is_system  boolean NOT NULL DEFAULT false,
			video      jsonb NOT NULL,
			audio      jsonb NOT NULL,
			created_at timestamptz NOT NULL DEFAULT now(),
			updated_at timestamptz NOT NULL DEFAULT now()
		)`,
		`CREATE UNIQUE INDEX encoding_profiles_name_unique ON encoding_profiles (name)`,

		`CREATE TABLE sources (
			id                 uuid PRIMARY KEY,
			name               text NOT NULL,
			type               text NOT NULL CHECK (type IN ('hls', 'rtmp', 'srt', 'file')),
			url                text,
			file_path          text,
			secret_ciphertext  text,
			secret_key_version smallint,
			options            jsonb NOT NULL DEFAULT '{}'::jsonb,
			probe              jsonb,
			health_status      text NOT NULL DEFAULT 'unknown' CHECK (health_status IN ('unknown', 'healthy', 'degraded', 'unreachable')),
			last_error         text,
			last_checked_at    timestamptz,
			created_by         uuid REFERENCES users (id) ON DELETE SET NULL,
			created_at         timestamptz NOT NULL DEFAULT now(),
			updated_at         timestamptz NOT NULL DEFAULT now(),
			deleted_at         timestamptz,
			CHECK ((type = 'file') = (file_path IS NOT NULL)),
			CHECK ((type <> 'file') = (url IS NOT NULL))
		)`,
		`CREATE INDEX sources_name_trgm ON sources USING gin (name gin_trgm_ops)`,

		`CREATE TABLE destinations (
			id                     uuid PRIMARY KEY,
			name                   text NOT NULL,
			platform               text NOT NULL CHECK (platform IN ('telegram', 'youtube', 'facebook', 'twitch', 'kick', 'custom_rtmp')),
			rtmp_url               text NOT NULL,
			stream_key_ciphertext  text,
			stream_key_key_version smallint,
			stream_key_hint        text,
			encoding_profile_id    uuid REFERENCES encoding_profiles (id) ON DELETE SET NULL,
			enabled                boolean NOT NULL DEFAULT true,
			health_status          text NOT NULL DEFAULT 'unknown' CHECK (health_status IN ('unknown', 'healthy', 'degraded', 'unreachable')),
			last_error             text,
			last_error_at          timestamptz,
			created_by             uuid REFERENCES users (id) ON DELETE SET NULL,
			created_at             timestamptz NOT NULL DEFAULT now(),
			updated_at             timestamptz NOT NULL DEFAULT now(),
			deleted_at             timestamptz
		)`,

		`CREATE TABLE broadcasts (
			id                  uuid PRIMARY KEY,
			name                text NOT NULL,
			description         text NOT NULL DEFAULT '',
			status              text NOT NULL DEFAULT 'draft'
			                    CHECK (status IN ('draft', 'scheduled', 'starting', 'live', 'reconnecting', 'stopping', 'stopped', 'failed')),
			encoding_profile_id uuid NOT NULL REFERENCES encoding_profiles (id) ON DELETE RESTRICT,
			overlay_template_id uuid,
			server_id           uuid REFERENCES streaming_servers (id) ON DELETE SET NULL,
			output_strategy     text NOT NULL DEFAULT 'auto' CHECK (output_strategy IN ('auto', 'tee', 'fanout')),
			recovery_policy     jsonb NOT NULL DEFAULT '{}'::jsonb,
			is_template         boolean NOT NULL DEFAULT false,
			created_by          uuid REFERENCES users (id) ON DELETE SET NULL,
			created_at          timestamptz NOT NULL DEFAULT now(),
			updated_at          timestamptz NOT NULL DEFAULT now(),
			deleted_at          timestamptz
		)`,
		`CREATE INDEX broadcasts_status_index ON broadcasts (status) WHERE deleted_at IS NULL`,
		`CREATE INDEX broadcasts_server_index ON broadcasts (server_id)`,

		`CREATE TABLE broadcast_sources (
			id           uuid PRIMARY KEY,
			broadcast_id uuid NOT NULL REFERENCES broadcasts (id) ON DELETE CASCADE,
			source_id    uuid NOT NULL REFERENCES sources (id) ON DELETE RESTRICT,
			role         text NOT NULL CHECK (role IN ('primary', 'fallback', 'slate')),
			priority     integer NOT NULL DEFAULT 0,
			options      jsonb NOT NULL DEFAULT '{}'::jsonb,
			UNIQUE (broadcast_id, role, priority)
		)`,
		`CREATE INDEX broadcast_sources_source_index ON broadcast_sources (source_id)`,

		`CREATE TABLE broadcast_destinations (
			id                  uuid PRIMARY KEY,
			broadcast_id        uuid NOT NULL REFERENCES broadcasts (id) ON DELETE CASCADE,
			destination_id      uuid NOT NULL REFERENCES destinations (id) ON DELETE RESTRICT,
			enabled             boolean NOT NULL DEFAULT true,
			encoding_profile_id uuid REFERENCES encoding_profiles (id) ON DELETE SET NULL,
			sort                integer NOT NULL DEFAULT 0,
			UNIQUE (broadcast_id, destination_id)
		)`,
		`CREATE INDEX broadcast_destinations_destination_index ON broadcast_destinations (destination_id)`,

		`CREATE TABLE broadcast_runs (
			id               uuid PRIMARY KEY,
			broadcast_id     uuid NOT NULL REFERENCES broadcasts (id) ON DELETE CASCADE,
			server_id        uuid REFERENCES streaming_servers (id) ON DELETE SET NULL,
			status           text NOT NULL CHECK (status IN ('starting', 'live', 'reconnecting', 'stopping', 'stopped', 'failed')),
			trigger          text NOT NULL CHECK (trigger IN ('manual', 'schedule', 'recovery', 'api')),
			triggered_by     uuid,
			config_snapshot  jsonb NOT NULL DEFAULT '{}'::jsonb,
			attempt          integer NOT NULL DEFAULT 1,
			process_identity jsonb NOT NULL DEFAULT '{}'::jsonb,
			started_at       timestamptz NOT NULL DEFAULT now(),
			live_at          timestamptz,
			ended_at         timestamptz,
			end_reason       text CHECK (end_reason IN ('user_stop', 'source_eof', 'error', 'schedule_end', 'node_lost', 'superseded')),
			error            text,
			created_at       timestamptz NOT NULL DEFAULT now(),
			updated_at       timestamptz NOT NULL DEFAULT now()
		)`,
		// The database guarantees at most one active run per broadcast.
		`CREATE UNIQUE INDEX broadcast_runs_one_active ON broadcast_runs (broadcast_id)
		 WHERE status IN ('starting', 'live', 'reconnecting', 'stopping')`,
		`CREATE INDEX broadcast_runs_server_status_index ON broadcast_runs (server_id, status)`,
		`CREATE INDEX broadcast_runs_broadcast_started_index ON broadcast_runs (broadcast_id, started_at DESC)`,

		`CREATE TABLE broadcast_run_outputs (
			id              uuid PRIMARY KEY,
			run_id          uuid NOT NULL REFERENCES broadcast_runs (id) ON DELETE CASCADE,
			destination_id  uuid NOT NULL REFERENCES destinations (id) ON DELETE CASCADE,
			status          text NOT NULL DEFAULT 'connecting' CHECK (status IN ('connecting', 'live', 'reconnecting', 'failed', 'stopped')),
			bytes_sent      bigint NOT NULL DEFAULT 0,
			reconnect_count integer NOT NULL DEFAULT 0,
			connected_at    timestamptz,
			last_error      text,
			last_error_at   timestamptz,
			UNIQUE (run_id, destination_id)
		)`,

		`CREATE TABLE broadcast_events (
			id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
			broadcast_id uuid NOT NULL REFERENCES broadcasts (id) ON DELETE CASCADE,
			run_id       uuid REFERENCES broadcast_runs (id) ON DELETE CASCADE,
			type         text NOT NULL,
			from_status  text,
			to_status    text,
			data         jsonb NOT NULL DEFAULT '{}'::jsonb,
			created_at   timestamptz NOT NULL DEFAULT now()
		)`,
		`CREATE INDEX broadcast_events_broadcast_index ON broadcast_events (broadcast_id, created_at DESC)`,
		`CREATE INDEX broadcast_events_type_index ON broadcast_events (type, created_at DESC)`,

		`CREATE TABLE broadcast_logs (
			id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
			run_id      uuid NOT NULL REFERENCES broadcast_runs (id) ON DELETE CASCADE,
			level       text NOT NULL,
			category    text NOT NULL,
			message     text NOT NULL,
			occurred_at timestamptz NOT NULL DEFAULT now()
		)`,
		`CREATE INDEX broadcast_logs_run_index ON broadcast_logs (run_id, occurred_at)`,

		`CREATE TABLE broadcast_statistics (
			run_id         uuid NOT NULL REFERENCES broadcast_runs (id) ON DELETE CASCADE,
			bucket         timestamptz NOT NULL,
			fps            real NOT NULL DEFAULT 0,
			bitrate_kbps   real NOT NULL DEFAULT 0,
			speed          real NOT NULL DEFAULT 0,
			frames         bigint NOT NULL DEFAULT 0,
			dropped_frames bigint NOT NULL DEFAULT 0,
			dup_frames     bigint NOT NULL DEFAULT 0,
			PRIMARY KEY (run_id, bucket)
		)`,
	)
}

func (r *M20261208000003CreateBroadcastCoreTables) Down() error {
	return execAll(`DROP TABLE IF EXISTS broadcast_statistics, broadcast_logs, broadcast_events, broadcast_run_outputs,
		broadcast_runs, broadcast_destinations, broadcast_sources, broadcasts, destinations, sources, encoding_profiles, streaming_servers`)
}
