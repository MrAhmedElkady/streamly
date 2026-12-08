package migrations

type M20261208000004CreateMediaAndOverlayTables struct{}

func (r *M20261208000004CreateMediaAndOverlayTables) Signature() string {
	return "20261208000004_create_media_and_overlay_tables"
}

func (r *M20261208000004CreateMediaAndOverlayTables) Up() error {
	return execAll(
		`CREATE TABLE media_folders (
			id         uuid PRIMARY KEY,
			parent_id  uuid REFERENCES media_folders (id) ON DELETE RESTRICT,
			name       text NOT NULL,
			created_at timestamptz NOT NULL DEFAULT now(),
			updated_at timestamptz NOT NULL DEFAULT now(),
			deleted_at timestamptz
		)`,
		`CREATE UNIQUE INDEX media_folders_name_unique ON media_folders (COALESCE(parent_id, '00000000-0000-0000-0000-000000000000'::uuid), lower(name)) WHERE deleted_at IS NULL`,

		`CREATE TABLE media_assets (
			id                uuid PRIMARY KEY,
			folder_id         uuid REFERENCES media_folders (id) ON DELETE SET NULL,
			kind              text NOT NULL CHECK (kind IN ('image', 'video', 'audio', 'font')),
			name              text NOT NULL,
			original_filename text NOT NULL,
			mime_type         text NOT NULL,
			size_bytes        bigint NOT NULL,
			sha256            text NOT NULL,
			storage_path      text NOT NULL,
			width             integer,
			height            integer,
			duration_ms       bigint,
			metadata          jsonb NOT NULL DEFAULT '{}'::jsonb,
			thumbnail_path    text,
			status            text NOT NULL DEFAULT 'processing' CHECK (status IN ('processing', 'ready', 'failed')),
			error             text,
			uploaded_by       uuid REFERENCES users (id) ON DELETE SET NULL,
			created_at        timestamptz NOT NULL DEFAULT now(),
			updated_at        timestamptz NOT NULL DEFAULT now(),
			deleted_at        timestamptz
		)`,
		`CREATE INDEX media_assets_folder_index ON media_assets (folder_id) WHERE deleted_at IS NULL`,
		`CREATE INDEX media_assets_kind_index ON media_assets (kind) WHERE deleted_at IS NULL`,
		`CREATE INDEX media_assets_sha_index ON media_assets (sha256)`,
		`CREATE INDEX media_assets_name_trgm ON media_assets USING gin (name gin_trgm_ops)`,

		`CREATE TABLE overlay_templates (
			id             uuid PRIMARY KEY,
			name           text NOT NULL,
			description    text NOT NULL DEFAULT '',
			canvas         jsonb NOT NULL,
			schema_version integer NOT NULL DEFAULT 1,
			created_by     uuid REFERENCES users (id) ON DELETE SET NULL,
			created_at     timestamptz NOT NULL DEFAULT now(),
			updated_at     timestamptz NOT NULL DEFAULT now(),
			deleted_at     timestamptz
		)`,
		`CREATE TABLE overlay_elements (
			id          uuid PRIMARY KEY,
			template_id uuid NOT NULL REFERENCES overlay_templates (id) ON DELETE CASCADE,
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
			asset_id    uuid REFERENCES media_assets (id) ON DELETE RESTRICT,
			props       jsonb NOT NULL DEFAULT '{}'::jsonb,
			timeline    jsonb,
			UNIQUE (template_id, z_index)
		)`,
		`CREATE INDEX overlay_elements_asset_index ON overlay_elements (asset_id) WHERE asset_id IS NOT NULL`,
		`ALTER TABLE broadcasts ADD CONSTRAINT broadcasts_overlay_template_fk
		 FOREIGN KEY (overlay_template_id) REFERENCES overlay_templates (id) ON DELETE SET NULL`,
	)
}

func (r *M20261208000004CreateMediaAndOverlayTables) Down() error {
	return execAll(
		`ALTER TABLE broadcasts DROP CONSTRAINT IF EXISTS broadcasts_overlay_template_fk`,
		`DROP TABLE IF EXISTS overlay_elements, overlay_templates, media_assets, media_folders`,
	)
}
