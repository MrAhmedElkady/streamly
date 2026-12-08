package migrations

type M20261208000005CreateOperationsTables struct{}

func (r *M20261208000005CreateOperationsTables) Signature() string {
	return "20261208000005_create_operations_tables"
}

func (r *M20261208000005CreateOperationsTables) Up() error {
	return execAll(
		`CREATE TABLE server_heartbeats (
			id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
			server_id       uuid NOT NULL REFERENCES streaming_servers (id) ON DELETE CASCADE,
			recorded_at     timestamptz NOT NULL DEFAULT now(),
			cpu_percent     real NOT NULL DEFAULT 0,
			ram_used_bytes  bigint NOT NULL DEFAULT 0,
			ram_total_bytes bigint NOT NULL DEFAULT 0,
			disk_used_bytes bigint NOT NULL DEFAULT 0,
			disk_total_bytes bigint NOT NULL DEFAULT 0,
			net_rx_bps      bigint NOT NULL DEFAULT 0,
			net_tx_bps      bigint NOT NULL DEFAULT 0,
			load_1          real NOT NULL DEFAULT 0,
			active_runs     integer NOT NULL DEFAULT 0
		)`,
		`CREATE INDEX server_heartbeats_server_time ON server_heartbeats (server_id, recorded_at DESC)`,
		`CREATE INDEX server_heartbeats_time ON server_heartbeats (recorded_at)`,

		`CREATE TABLE playlists (
			id         uuid PRIMARY KEY,
			name       text NOT NULL,
			loop       boolean NOT NULL DEFAULT true,
			created_at timestamptz NOT NULL DEFAULT now(),
			updated_at timestamptz NOT NULL DEFAULT now()
		)`,
		`CREATE TABLE playlist_items (
			id             uuid PRIMARY KEY,
			playlist_id    uuid NOT NULL REFERENCES playlists (id) ON DELETE CASCADE,
			media_asset_id uuid NOT NULL REFERENCES media_assets (id) ON DELETE RESTRICT,
			position       integer NOT NULL,
			UNIQUE (playlist_id, position)
		)`,
		`ALTER TABLE sources DROP CONSTRAINT IF EXISTS sources_type_check`,
		`ALTER TABLE sources ADD CONSTRAINT sources_type_check CHECK (type IN ('hls', 'rtmp', 'srt', 'file', 'playlist'))`,
		`ALTER TABLE sources ADD COLUMN playlist_id uuid REFERENCES playlists (id) ON DELETE RESTRICT`,
		`ALTER TABLE sources DROP CONSTRAINT IF EXISTS sources_check`,
		`ALTER TABLE sources DROP CONSTRAINT IF EXISTS sources_check1`,
		`ALTER TABLE sources ADD CONSTRAINT sources_location_check CHECK (
			(type = 'file' AND file_path IS NOT NULL) OR
			(type = 'playlist' AND playlist_id IS NOT NULL) OR
			(type IN ('hls', 'rtmp', 'srt') AND url IS NOT NULL))`,

		`CREATE TABLE broadcast_schedules (
			id                uuid PRIMARY KEY,
			broadcast_id      uuid NOT NULL REFERENCES broadcasts (id) ON DELETE CASCADE,
			kind              text NOT NULL CHECK (kind IN ('once', 'recurring')),
			timezone          text NOT NULL DEFAULT 'UTC',
			starts_at         timestamptz NOT NULL,
			rrule             text,
			duration_seconds  integer CHECK (duration_seconds IS NULL OR duration_seconds > 0),
			next_run_at       timestamptz,
			last_triggered_at timestamptz,
			stop_at           timestamptz,
			enabled           boolean NOT NULL DEFAULT true,
			created_by        uuid REFERENCES users (id) ON DELETE SET NULL,
			created_at        timestamptz NOT NULL DEFAULT now(),
			updated_at        timestamptz NOT NULL DEFAULT now()
		)`,
		`CREATE INDEX broadcast_schedules_due ON broadcast_schedules (next_run_at) WHERE enabled`,
		`CREATE INDEX broadcast_schedules_stop ON broadcast_schedules (stop_at) WHERE stop_at IS NOT NULL`,
		`CREATE INDEX broadcast_schedules_broadcast ON broadcast_schedules (broadcast_id)`,

		`CREATE TABLE notification_channels (
			id                 uuid PRIMARY KEY,
			type               text NOT NULL CHECK (type IN ('email', 'telegram', 'webhook')),
			name               text NOT NULL,
			config_ciphertext  text NOT NULL,
			config_key_version smallint NOT NULL,
			config_hint        text NOT NULL DEFAULT '',
			enabled            boolean NOT NULL DEFAULT true,
			last_error         text,
			last_sent_at       timestamptz,
			created_at         timestamptz NOT NULL DEFAULT now(),
			updated_at         timestamptz NOT NULL DEFAULT now()
		)`,
		`CREATE TABLE notification_rules (
			id               uuid PRIMARY KEY,
			channel_id       uuid NOT NULL REFERENCES notification_channels (id) ON DELETE CASCADE,
			event_type       text NOT NULL,
			throttle_seconds integer NOT NULL DEFAULT 300,
			enabled          boolean NOT NULL DEFAULT true,
			UNIQUE (channel_id, event_type)
		)`,
		`CREATE TABLE notifications (
			id         uuid PRIMARY KEY,
			type       text NOT NULL,
			severity   text NOT NULL CHECK (severity IN ('info', 'warning', 'critical')),
			title      text NOT NULL,
			body       text NOT NULL DEFAULT '',
			link       text,
			data       jsonb NOT NULL DEFAULT '{}'::jsonb,
			created_at timestamptz NOT NULL DEFAULT now()
		)`,
		`CREATE INDEX notifications_created ON notifications (created_at DESC)`,
		`CREATE TABLE notification_reads (
			notification_id uuid NOT NULL REFERENCES notifications (id) ON DELETE CASCADE,
			user_id         uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
			read_at         timestamptz NOT NULL DEFAULT now(),
			PRIMARY KEY (notification_id, user_id)
		)`,
		`CREATE TABLE notification_deliveries (
			id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
			notification_id uuid NOT NULL REFERENCES notifications (id) ON DELETE CASCADE,
			channel_id      uuid NOT NULL REFERENCES notification_channels (id) ON DELETE CASCADE,
			status          text NOT NULL CHECK (status IN ('sent', 'failed', 'throttled')),
			error           text,
			created_at      timestamptz NOT NULL DEFAULT now()
		)`,
		`CREATE INDEX notification_deliveries_channel ON notification_deliveries (channel_id, created_at DESC)`,
	)
}

func (r *M20261208000005CreateOperationsTables) Down() error {
	return execAll(
		`DROP TABLE IF EXISTS notification_deliveries, notification_reads, notifications, notification_rules, notification_channels, broadcast_schedules`,
		`ALTER TABLE sources DROP CONSTRAINT IF EXISTS sources_location_check`,
		`ALTER TABLE sources DROP COLUMN IF EXISTS playlist_id`,
		`DROP TABLE IF EXISTS playlist_items, playlists, server_heartbeats`,
	)
}
