package migrations

import "streamly/app/facades"

// M20261208000001CreateSchema creates Streamly's whole schema in SQLite.
//
// Conventions: IDs are UUIDv7 text; JSON is stored as text; timestamps are
// UTC text in sqlitedb.TimeLayout ("2006-01-02 15:04:05.000"), declared
// datetime so the driver scans them back to time.Time.
type M20261208000001CreateSchema struct{}

func (r *M20261208000001CreateSchema) Signature() string {
	return "20261208000001_create_schema"
}

// ts is the default for created/updated columns, in the driver's layout.
const ts = `(strftime('%Y-%m-%d %H:%M:%f', 'now'))`

func (r *M20261208000001CreateSchema) Up() error {
	return execAll(
		// --- identity -------------------------------------------------------
		`CREATE TABLE users (
			id            text PRIMARY KEY,
			name          text NOT NULL,
			email         text NOT NULL COLLATE NOCASE,
			password      text NOT NULL,
			timezone      text NOT NULL DEFAULT 'UTC',
			preferences   text NOT NULL DEFAULT '{}',
			last_login_at datetime,
			disabled_at   datetime,
			created_at    datetime NOT NULL DEFAULT `+ts+`,
			updated_at    datetime NOT NULL DEFAULT `+ts+`,
			deleted_at    datetime
		)`,
		`CREATE UNIQUE INDEX users_email_unique ON users (email COLLATE NOCASE) WHERE deleted_at IS NULL`,
		`CREATE TABLE roles (
			id          text PRIMARY KEY,
			name        text NOT NULL UNIQUE,
			description text NOT NULL DEFAULT '',
			is_system   boolean NOT NULL DEFAULT false,
			created_at  datetime NOT NULL DEFAULT `+ts+`,
			updated_at  datetime NOT NULL DEFAULT `+ts+`
		)`,
		`CREATE TABLE permissions (
			id          text PRIMARY KEY,
			key         text NOT NULL UNIQUE,
			description text NOT NULL DEFAULT '',
			created_at  datetime NOT NULL DEFAULT `+ts+`,
			updated_at  datetime NOT NULL DEFAULT `+ts+`
		)`,
		`CREATE TABLE role_permissions (
			role_id       text NOT NULL REFERENCES roles (id) ON DELETE CASCADE,
			permission_id text NOT NULL REFERENCES permissions (id) ON DELETE CASCADE,
			PRIMARY KEY (role_id, permission_id)
		)`,
		`CREATE TABLE user_roles (
			user_id text NOT NULL REFERENCES users (id) ON DELETE CASCADE,
			role_id text NOT NULL REFERENCES roles (id) ON DELETE CASCADE,
			PRIMARY KEY (user_id, role_id)
		)`,
		`CREATE INDEX user_roles_role_id_index ON user_roles (role_id)`,
		`CREATE TABLE api_tokens (
			id           text PRIMARY KEY,
			user_id      text NOT NULL REFERENCES users (id) ON DELETE CASCADE,
			name         text NOT NULL,
			token_hash   text NOT NULL UNIQUE,
			abilities    text NOT NULL DEFAULT '[]',
			last_used_at datetime,
			expires_at   datetime,
			revoked_at   datetime,
			created_at   datetime NOT NULL DEFAULT `+ts+`,
			updated_at   datetime NOT NULL DEFAULT `+ts+`
		)`,
		`CREATE INDEX api_tokens_user_id_index ON api_tokens (user_id)`,
		`CREATE TABLE audit_logs (
			id           text PRIMARY KEY,
			actor_type   text NOT NULL CHECK (actor_type IN ('user', 'api_token', 'node', 'system')),
			actor_id     text,
			action       text NOT NULL,
			subject_type text,
			subject_id   text,
			changes      text NOT NULL DEFAULT '{}',
			ip           text,
			user_agent   text,
			request_id   text,
			created_at   datetime NOT NULL DEFAULT `+ts+`
		)`,
		`CREATE INDEX audit_logs_subject_index ON audit_logs (subject_type, subject_id, created_at DESC)`,
		`CREATE INDEX audit_logs_actor_index ON audit_logs (actor_id, created_at DESC)`,
		`CREATE INDEX audit_logs_created_at_index ON audit_logs (created_at)`,
		`CREATE TABLE system_settings (
			key        text PRIMARY KEY,
			value      text NOT NULL,
			updated_by text REFERENCES users (id) ON DELETE SET NULL,
			updated_at datetime NOT NULL DEFAULT `+ts+`
		)`,
		`CREATE TABLE sessions (
			id            text PRIMARY KEY,
			payload       text NOT NULL,
			last_activity datetime NOT NULL
		)`,
		`CREATE INDEX sessions_last_activity_index ON sessions (last_activity)`,

		// --- servers and profiles ------------------------------------------
		`CREATE TABLE streaming_servers (
			id                  text PRIMARY KEY,
			name                text NOT NULL,
			kind                text NOT NULL CHECK (kind IN ('local', 'remote')),
			hostname            text NOT NULL DEFAULT '',
			ip_address          text,
			os                  text NOT NULL DEFAULT '',
			arch                text NOT NULL DEFAULT '',
			go_version          text NOT NULL DEFAULT '',
			ffmpeg_version      text NOT NULL DEFAULT '',
			cpu_model           text NOT NULL DEFAULT '',
			cpu_cores           integer NOT NULL DEFAULT 0,
			ram_total_bytes     integer NOT NULL DEFAULT 0,
			disk_total_bytes    integer NOT NULL DEFAULT 0,
			capabilities        text NOT NULL DEFAULT '{}',
			public_key          blob,
			status              text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'online', 'degraded', 'offline', 'disabled')),
			max_concurrent_runs integer NOT NULL DEFAULT 10,
			labels              text NOT NULL DEFAULT '{}',
			last_heartbeat_at   datetime,
			created_at          datetime NOT NULL DEFAULT `+ts+`,
			updated_at          datetime NOT NULL DEFAULT `+ts+`,
			deleted_at          datetime
		)`,
		`CREATE UNIQUE INDEX streaming_servers_name_unique ON streaming_servers (name) WHERE deleted_at IS NULL`,
		`CREATE UNIQUE INDEX streaming_servers_one_local ON streaming_servers (kind) WHERE kind = 'local' AND deleted_at IS NULL`,
		`CREATE TABLE server_enrollment_tokens (
			id                text PRIMARY KEY,
			token_hash        text NOT NULL UNIQUE,
			created_by        text REFERENCES users (id) ON DELETE SET NULL,
			expires_at        datetime NOT NULL,
			used_at           datetime,
			used_by_server_id text REFERENCES streaming_servers (id) ON DELETE SET NULL,
			created_at        datetime NOT NULL DEFAULT `+ts+`
		)`,
		`CREATE TABLE server_heartbeats (
			id               integer PRIMARY KEY AUTOINCREMENT,
			server_id        text NOT NULL REFERENCES streaming_servers (id) ON DELETE CASCADE,
			recorded_at      datetime NOT NULL DEFAULT `+ts+`,
			cpu_percent      real NOT NULL DEFAULT 0,
			ram_used_bytes   integer NOT NULL DEFAULT 0,
			ram_total_bytes  integer NOT NULL DEFAULT 0,
			disk_used_bytes  integer NOT NULL DEFAULT 0,
			disk_total_bytes integer NOT NULL DEFAULT 0,
			net_rx_bps       integer NOT NULL DEFAULT 0,
			net_tx_bps       integer NOT NULL DEFAULT 0,
			load_1           real NOT NULL DEFAULT 0,
			active_runs      integer NOT NULL DEFAULT 0
		)`,
		`CREATE INDEX server_heartbeats_server_time ON server_heartbeats (server_id, recorded_at DESC)`,
		`CREATE INDEX server_heartbeats_time ON server_heartbeats (recorded_at)`,
		`CREATE TABLE encoding_profiles (
			id         text PRIMARY KEY,
			name       text NOT NULL,
			is_system  boolean NOT NULL DEFAULT false,
			video      text NOT NULL,
			audio      text NOT NULL,
			created_at datetime NOT NULL DEFAULT `+ts+`,
			updated_at datetime NOT NULL DEFAULT `+ts+`
		)`,
		`CREATE UNIQUE INDEX encoding_profiles_name_unique ON encoding_profiles (name)`,

		// --- media and overlays --------------------------------------------
		`CREATE TABLE media_folders (
			id         text PRIMARY KEY,
			parent_id  text REFERENCES media_folders (id) ON DELETE RESTRICT,
			name       text NOT NULL,
			created_at datetime NOT NULL DEFAULT `+ts+`,
			updated_at datetime NOT NULL DEFAULT `+ts+`,
			deleted_at datetime
		)`,
		`CREATE UNIQUE INDEX media_folders_name_unique ON media_folders (COALESCE(parent_id, ''), lower(name)) WHERE deleted_at IS NULL`,
		`CREATE TABLE media_assets (
			id                text PRIMARY KEY,
			folder_id         text REFERENCES media_folders (id) ON DELETE SET NULL,
			kind              text NOT NULL CHECK (kind IN ('image', 'video', 'audio', 'font')),
			name              text NOT NULL,
			original_filename text NOT NULL,
			mime_type         text NOT NULL,
			size_bytes        integer NOT NULL,
			sha256            text NOT NULL,
			storage_path      text NOT NULL,
			width             integer,
			height            integer,
			duration_ms       integer,
			metadata          text NOT NULL DEFAULT '{}',
			thumbnail_path    text,
			status            text NOT NULL DEFAULT 'processing' CHECK (status IN ('processing', 'ready', 'failed')),
			error             text,
			uploaded_by       text REFERENCES users (id) ON DELETE SET NULL,
			created_at        datetime NOT NULL DEFAULT `+ts+`,
			updated_at        datetime NOT NULL DEFAULT `+ts+`,
			deleted_at        datetime
		)`,
		`CREATE INDEX media_assets_folder_index ON media_assets (folder_id) WHERE deleted_at IS NULL`,
		`CREATE INDEX media_assets_kind_index ON media_assets (kind) WHERE deleted_at IS NULL`,
		`CREATE INDEX media_assets_sha_index ON media_assets (sha256)`,
		`CREATE TABLE overlay_templates (
			id             text PRIMARY KEY,
			name           text NOT NULL,
			description    text NOT NULL DEFAULT '',
			canvas         text NOT NULL,
			schema_version integer NOT NULL DEFAULT 1,
			created_by     text REFERENCES users (id) ON DELETE SET NULL,
			created_at     datetime NOT NULL DEFAULT `+ts+`,
			updated_at     datetime NOT NULL DEFAULT `+ts+`,
			deleted_at     datetime
		)`,
		`CREATE TABLE overlay_elements (
			id          text PRIMARY KEY,
			template_id text NOT NULL REFERENCES overlay_templates (id) ON DELETE CASCADE,
			type        text NOT NULL,
			name        text NOT NULL,
			z_index     integer NOT NULL,
			x           real NOT NULL,
			y           real NOT NULL,
			width       real NOT NULL,
			height      real NOT NULL,
			rotation    real NOT NULL DEFAULT 0,
			opacity     real NOT NULL DEFAULT 1,
			visible     boolean NOT NULL DEFAULT true,
			locked      boolean NOT NULL DEFAULT false,
			asset_id    text REFERENCES media_assets (id) ON DELETE RESTRICT,
			props       text NOT NULL DEFAULT '{}',
			timeline    text,
			UNIQUE (template_id, z_index)
		)`,
		`CREATE INDEX overlay_elements_asset_index ON overlay_elements (asset_id) WHERE asset_id IS NOT NULL`,
		`CREATE TABLE playlists (
			id         text PRIMARY KEY,
			name       text NOT NULL,
			loop       boolean NOT NULL DEFAULT true,
			created_at datetime NOT NULL DEFAULT `+ts+`,
			updated_at datetime NOT NULL DEFAULT `+ts+`
		)`,
		`CREATE TABLE playlist_items (
			id             text PRIMARY KEY,
			playlist_id    text NOT NULL REFERENCES playlists (id) ON DELETE CASCADE,
			media_asset_id text NOT NULL REFERENCES media_assets (id) ON DELETE RESTRICT,
			position       integer NOT NULL,
			UNIQUE (playlist_id, position)
		)`,

		// --- sources, destinations, broadcasts -----------------------------
		`CREATE TABLE sources (
			id                 text PRIMARY KEY,
			name               text NOT NULL,
			type               text NOT NULL CHECK (type IN ('hls', 'rtmp', 'srt', 'file', 'playlist')),
			url                text,
			file_path          text,
			playlist_id        text REFERENCES playlists (id) ON DELETE RESTRICT,
			secret_ciphertext  text,
			secret_key_version integer,
			options            text NOT NULL DEFAULT '{}',
			probe              text,
			health_status      text NOT NULL DEFAULT 'unknown' CHECK (health_status IN ('unknown', 'healthy', 'degraded', 'unreachable')),
			last_error         text,
			last_checked_at    datetime,
			created_by         text REFERENCES users (id) ON DELETE SET NULL,
			created_at         datetime NOT NULL DEFAULT `+ts+`,
			updated_at         datetime NOT NULL DEFAULT `+ts+`,
			deleted_at         datetime,
			CONSTRAINT sources_location_check CHECK (
				(type = 'file' AND file_path IS NOT NULL) OR
				(type = 'playlist' AND playlist_id IS NOT NULL) OR
				(type IN ('hls', 'rtmp', 'srt') AND url IS NOT NULL))
		)`,
		`CREATE TABLE destinations (
			id                     text PRIMARY KEY,
			name                   text NOT NULL,
			platform               text NOT NULL CHECK (platform IN ('telegram', 'youtube', 'facebook', 'twitch', 'kick', 'custom_rtmp')),
			rtmp_url               text NOT NULL,
			stream_key_ciphertext  text,
			stream_key_key_version integer,
			stream_key_hint        text,
			encoding_profile_id    text REFERENCES encoding_profiles (id) ON DELETE SET NULL,
			enabled                boolean NOT NULL DEFAULT true,
			health_status          text NOT NULL DEFAULT 'unknown' CHECK (health_status IN ('unknown', 'healthy', 'degraded', 'unreachable')),
			last_error             text,
			last_error_at          datetime,
			created_by             text REFERENCES users (id) ON DELETE SET NULL,
			created_at             datetime NOT NULL DEFAULT `+ts+`,
			updated_at             datetime NOT NULL DEFAULT `+ts+`,
			deleted_at             datetime
		)`,
		`CREATE TABLE broadcasts (
			id                  text PRIMARY KEY,
			name                text NOT NULL,
			description         text NOT NULL DEFAULT '',
			status              text NOT NULL DEFAULT 'draft'
			                    CHECK (status IN ('draft', 'scheduled', 'starting', 'live', 'reconnecting', 'stopping', 'stopped', 'failed')),
			encoding_profile_id text NOT NULL REFERENCES encoding_profiles (id) ON DELETE RESTRICT,
			overlay_template_id text REFERENCES overlay_templates (id) ON DELETE SET NULL,
			server_id           text REFERENCES streaming_servers (id) ON DELETE SET NULL,
			output_strategy     text NOT NULL DEFAULT 'auto' CHECK (output_strategy IN ('auto', 'tee', 'fanout')),
			recovery_policy     text NOT NULL DEFAULT '{}',
			is_template         boolean NOT NULL DEFAULT false,
			created_by          text REFERENCES users (id) ON DELETE SET NULL,
			created_at          datetime NOT NULL DEFAULT `+ts+`,
			updated_at          datetime NOT NULL DEFAULT `+ts+`,
			deleted_at          datetime
		)`,
		`CREATE INDEX broadcasts_status_index ON broadcasts (status) WHERE deleted_at IS NULL`,
		`CREATE INDEX broadcasts_server_index ON broadcasts (server_id)`,
		`CREATE TABLE broadcast_sources (
			id           text PRIMARY KEY,
			broadcast_id text NOT NULL REFERENCES broadcasts (id) ON DELETE CASCADE,
			source_id    text NOT NULL REFERENCES sources (id) ON DELETE RESTRICT,
			role         text NOT NULL CHECK (role IN ('primary', 'fallback', 'slate')),
			priority     integer NOT NULL DEFAULT 0,
			options      text NOT NULL DEFAULT '{}',
			UNIQUE (broadcast_id, role, priority)
		)`,
		`CREATE INDEX broadcast_sources_source_index ON broadcast_sources (source_id)`,
		`CREATE TABLE broadcast_destinations (
			id                  text PRIMARY KEY,
			broadcast_id        text NOT NULL REFERENCES broadcasts (id) ON DELETE CASCADE,
			destination_id      text NOT NULL REFERENCES destinations (id) ON DELETE RESTRICT,
			enabled             boolean NOT NULL DEFAULT true,
			encoding_profile_id text REFERENCES encoding_profiles (id) ON DELETE SET NULL,
			sort                integer NOT NULL DEFAULT 0,
			UNIQUE (broadcast_id, destination_id)
		)`,
		`CREATE INDEX broadcast_destinations_destination_index ON broadcast_destinations (destination_id)`,
		`CREATE TABLE broadcast_runs (
			id               text PRIMARY KEY,
			broadcast_id     text NOT NULL REFERENCES broadcasts (id) ON DELETE CASCADE,
			server_id        text REFERENCES streaming_servers (id) ON DELETE SET NULL,
			status           text NOT NULL CHECK (status IN ('starting', 'live', 'reconnecting', 'stopping', 'stopped', 'failed')),
			trigger          text NOT NULL CHECK (trigger IN ('manual', 'schedule', 'recovery', 'api')),
			triggered_by     text,
			config_snapshot  text NOT NULL DEFAULT '{}',
			attempt          integer NOT NULL DEFAULT 1,
			process_identity text NOT NULL DEFAULT '{}',
			started_at       datetime NOT NULL DEFAULT `+ts+`,
			live_at          datetime,
			ended_at         datetime,
			end_reason       text CHECK (end_reason IN ('user_stop', 'source_eof', 'error', 'schedule_end', 'node_lost', 'superseded', 'shutdown')),
			error            text,
			created_at       datetime NOT NULL DEFAULT `+ts+`,
			updated_at       datetime NOT NULL DEFAULT `+ts+`
		)`,
		// The database guarantees at most one active run per broadcast.
		`CREATE UNIQUE INDEX broadcast_runs_one_active ON broadcast_runs (broadcast_id)
		 WHERE status IN ('starting', 'live', 'reconnecting', 'stopping')`,
		`CREATE INDEX broadcast_runs_server_status_index ON broadcast_runs (server_id, status)`,
		`CREATE INDEX broadcast_runs_broadcast_started_index ON broadcast_runs (broadcast_id, started_at DESC)`,
		`CREATE INDEX broadcast_runs_started_index ON broadcast_runs (started_at)`,
		`CREATE TABLE broadcast_run_outputs (
			id              text PRIMARY KEY,
			run_id          text NOT NULL REFERENCES broadcast_runs (id) ON DELETE CASCADE,
			destination_id  text NOT NULL REFERENCES destinations (id) ON DELETE CASCADE,
			status          text NOT NULL DEFAULT 'connecting' CHECK (status IN ('connecting', 'live', 'reconnecting', 'failed', 'stopped')),
			bytes_sent      integer NOT NULL DEFAULT 0,
			reconnect_count integer NOT NULL DEFAULT 0,
			connected_at    datetime,
			last_error      text,
			last_error_at   datetime,
			UNIQUE (run_id, destination_id)
		)`,
		`CREATE TABLE broadcast_events (
			id           integer PRIMARY KEY AUTOINCREMENT,
			broadcast_id text NOT NULL REFERENCES broadcasts (id) ON DELETE CASCADE,
			run_id       text REFERENCES broadcast_runs (id) ON DELETE CASCADE,
			type         text NOT NULL,
			from_status  text,
			to_status    text,
			data         text NOT NULL DEFAULT '{}',
			created_at   datetime NOT NULL DEFAULT `+ts+`
		)`,
		`CREATE INDEX broadcast_events_broadcast_index ON broadcast_events (broadcast_id, created_at DESC)`,
		`CREATE INDEX broadcast_events_type_index ON broadcast_events (type, created_at DESC)`,
		`CREATE TABLE broadcast_logs (
			id          integer PRIMARY KEY AUTOINCREMENT,
			run_id      text NOT NULL REFERENCES broadcast_runs (id) ON DELETE CASCADE,
			level       text NOT NULL,
			category    text NOT NULL,
			message     text NOT NULL,
			occurred_at datetime NOT NULL DEFAULT `+ts+`
		)`,
		`CREATE INDEX broadcast_logs_run_index ON broadcast_logs (run_id, occurred_at)`,
		`CREATE TABLE broadcast_statistics (
			run_id         text NOT NULL REFERENCES broadcast_runs (id) ON DELETE CASCADE,
			bucket         datetime NOT NULL,
			fps            real NOT NULL DEFAULT 0,
			bitrate_kbps   real NOT NULL DEFAULT 0,
			speed          real NOT NULL DEFAULT 0,
			frames         integer NOT NULL DEFAULT 0,
			dropped_frames integer NOT NULL DEFAULT 0,
			dup_frames     integer NOT NULL DEFAULT 0,
			PRIMARY KEY (run_id, bucket)
		)`,
		`CREATE TABLE broadcast_schedules (
			id                text PRIMARY KEY,
			broadcast_id      text NOT NULL REFERENCES broadcasts (id) ON DELETE CASCADE,
			kind              text NOT NULL CHECK (kind IN ('once', 'recurring')),
			timezone          text NOT NULL DEFAULT 'UTC',
			starts_at         datetime NOT NULL,
			rrule             text,
			duration_seconds  integer CHECK (duration_seconds IS NULL OR duration_seconds > 0),
			next_run_at       datetime,
			last_triggered_at datetime,
			stop_at           datetime,
			enabled           boolean NOT NULL DEFAULT true,
			created_by        text REFERENCES users (id) ON DELETE SET NULL,
			created_at        datetime NOT NULL DEFAULT `+ts+`,
			updated_at        datetime NOT NULL DEFAULT `+ts+`
		)`,
		`CREATE INDEX broadcast_schedules_due ON broadcast_schedules (next_run_at) WHERE enabled`,
		`CREATE INDEX broadcast_schedules_stop ON broadcast_schedules (stop_at) WHERE stop_at IS NOT NULL`,
		`CREATE INDEX broadcast_schedules_broadcast ON broadcast_schedules (broadcast_id)`,

		// --- notifications --------------------------------------------------
		`CREATE TABLE notification_channels (
			id                 text PRIMARY KEY,
			type               text NOT NULL CHECK (type IN ('email', 'telegram', 'webhook')),
			name               text NOT NULL,
			config_ciphertext  text NOT NULL,
			config_key_version integer NOT NULL,
			config_hint        text NOT NULL DEFAULT '',
			enabled            boolean NOT NULL DEFAULT true,
			last_error         text,
			last_sent_at       datetime,
			created_at         datetime NOT NULL DEFAULT `+ts+`,
			updated_at         datetime NOT NULL DEFAULT `+ts+`
		)`,
		`CREATE TABLE notification_rules (
			id               text PRIMARY KEY,
			channel_id       text NOT NULL REFERENCES notification_channels (id) ON DELETE CASCADE,
			event_type       text NOT NULL,
			throttle_seconds integer NOT NULL DEFAULT 300,
			enabled          boolean NOT NULL DEFAULT true,
			UNIQUE (channel_id, event_type)
		)`,
		`CREATE TABLE notifications (
			id         text PRIMARY KEY,
			type       text NOT NULL,
			severity   text NOT NULL CHECK (severity IN ('info', 'warning', 'critical')),
			title      text NOT NULL,
			body       text NOT NULL DEFAULT '',
			link       text,
			data       text NOT NULL DEFAULT '{}',
			created_at datetime NOT NULL DEFAULT `+ts+`
		)`,
		`CREATE INDEX notifications_created ON notifications (created_at DESC)`,
		`CREATE TABLE notification_reads (
			notification_id text NOT NULL REFERENCES notifications (id) ON DELETE CASCADE,
			user_id         text NOT NULL REFERENCES users (id) ON DELETE CASCADE,
			read_at         datetime NOT NULL DEFAULT `+ts+`,
			PRIMARY KEY (notification_id, user_id)
		)`,
		`CREATE TABLE notification_deliveries (
			id              integer PRIMARY KEY AUTOINCREMENT,
			notification_id text NOT NULL REFERENCES notifications (id) ON DELETE CASCADE,
			channel_id      text NOT NULL REFERENCES notification_channels (id) ON DELETE CASCADE,
			status          text NOT NULL CHECK (status IN ('sent', 'failed', 'throttled')),
			error           text,
			created_at      datetime NOT NULL DEFAULT `+ts+`
		)`,
		`CREATE INDEX notification_deliveries_channel ON notification_deliveries (channel_id, created_at DESC)`,
	)
}

func (r *M20261208000001CreateSchema) Down() error {
	tables := []string{
		"notification_deliveries", "notification_reads", "notifications", "notification_rules", "notification_channels",
		"broadcast_schedules", "broadcast_statistics", "broadcast_logs", "broadcast_events", "broadcast_run_outputs",
		"broadcast_runs", "broadcast_destinations", "broadcast_sources", "broadcasts", "destinations", "sources",
		"playlist_items", "playlists", "overlay_elements", "overlay_templates", "media_assets", "media_folders",
		"encoding_profiles", "server_heartbeats", "server_enrollment_tokens", "streaming_servers",
		"sessions", "system_settings", "audit_logs", "api_tokens", "user_roles", "role_permissions",
		"permissions", "roles", "users",
	}
	for _, t := range tables {
		if err := execAll(`DROP TABLE IF EXISTS ` + t); err != nil {
			return err
		}
	}
	return nil
}

// execAll runs raw SQL statements in order.
func execAll(statements ...string) error {
	for _, sql := range statements {
		if err := facades.Schema().Sql(sql); err != nil {
			return err
		}
	}
	return nil
}
