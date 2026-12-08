# Streamly — Database Schema Proposal

Status: Phase 1 design · 2026-12-08

> **Storage now:** Streamly stores this schema in one SQLite file, encrypted
> with `DB_KEY` (see `database/migrations/20261208000001_create_schema.go`,
> the source of truth). The design below was written for PostgreSQL. Its
> types map as follows: `uuid`, `citext`, `inet`, `jsonb` → `text` (emails
> use `COLLATE NOCASE`); `timestamptz` → `datetime` holding UTC text in the
> fixed layout `2006-01-02 15:04:05.000`; `bigint identity` → `integer
> PRIMARY KEY AUTOINCREMENT`; `bytea` → `blob`. The trigram (`pg_trgm`)
> indexes were dropped; name search uses `LIKE`. Partial unique indexes,
> CHECK constraints and foreign keys work as described.

## Conventions

- **Primary keys**: `uuid`, generated in Go as **UUIDv7** (time-ordered, so
  B-tree inserts stay local; safe to expose in URLs). PostgreSQL 17 has no
  built-in `uuidv7()`, so the default is set by the model, not the database.
- Timestamps are `timestamptz`. Mutable tables have `created_at`/`updated_at`;
  user-facing configuration tables have `deleted_at` (soft delete).
- Enumerations are `text` + `CHECK` constraint (easier to migrate than
  PostgreSQL `enum` types).
- Flexible, type-specific settings are `jsonb`, validated in Go before writing.
- Secrets are stored as `*_ciphertext text` + `*_key_version smallint`;
  plaintext never touches the database.
- Partial indexes and `CHECK` constraints are added with raw SQL in migrations
  (the Goravel schema builder does not express them).

Legend: **PK** primary key · **FK** foreign key · **U** unique · **IX** index.

---

## 1. Identity and access

### users
| column | type | notes |
|---|---|---|
| id | uuid PK | |
| name | text | |
| email | citext U | needs `CREATE EXTENSION citext` (first migration, with `pg_trgm`) |
| password | text | Goravel hash (bcrypt/argon2) |
| timezone | text | IANA, default `UTC` |
| preferences | jsonb | theme, density, accent, sidebar |
| last_login_at | timestamptz | |
| disabled_at | timestamptz | null = active |
| timestamps, deleted_at | | |

### roles · permissions · role_permissions · user_roles
- `roles(id PK, name U, description, is_system bool)` — seeded: `owner`, `admin`, `operator`, `viewer`.
- `permissions(id PK, key U)` — e.g. `broadcasts.start`, `destinations.manage`, `nodes.manage`, `settings.manage`.
- `role_permissions(role_id FK, permission_id FK, PK(role_id, permission_id))`
- `user_roles(user_id FK, role_id FK, PK(user_id, role_id))`

### api_tokens
`id PK, user_id FK, name, token_hash text U (SHA-256), abilities jsonb, last_used_at, expires_at, revoked_at, created_at`

### audit_logs (append-only)
`id PK, actor_type text (user|api_token|node|system), actor_id uuid, action text, subject_type, subject_id uuid, changes jsonb (secrets removed), ip inet, user_agent text, request_id text, created_at`
IX `(subject_type, subject_id, created_at DESC)`, IX `(actor_id, created_at DESC)`, IX `(created_at)`.

---

## 2. Infrastructure

### streaming_servers
| column | type | notes |
|---|---|---|
| id | uuid PK | |
| name | text U | |
| kind | text | `local` \| `remote` |
| hostname, ip_address | text, inet | reported by the agent |
| os, arch, go_version, ffmpeg_version | text | |
| cpu_model | text | |
| cpu_cores | int | |
| ram_total_bytes, disk_total_bytes | bigint | |
| capabilities | jsonb | usable encoders, hwaccels, rtmps support, protocols |
| public_key | bytea | Ed25519, set at enrollment |
| status | text | `pending` `online` `degraded` `offline` `disabled` |
| max_concurrent_runs | int | |
| labels | jsonb | for placement |
| last_heartbeat_at | timestamptz | IX |
| timestamps, deleted_at | | |

### server_enrollment_tokens
`id PK, token_hash U, created_by FK users, expires_at, used_at, used_by_server_id FK`

### server_heartbeats (time series)
`id bigint identity PK, server_id FK, recorded_at timestamptz, cpu_percent real, ram_used_bytes bigint, disk_used_bytes bigint, net_rx_bps bigint, net_tx_bps bigint, load_1 real, active_runs int`
IX `(server_id, recorded_at DESC)`. Partitioned by month; raw rows kept 7 days, then rolled up into `server_heartbeats_hourly`.

---

## 3. Media

### media_folders
`id PK, parent_id FK self (null = root), name, path_cache text, timestamps, deleted_at`
U `(parent_id, name)` where not deleted.

### media_assets
| column | type | notes |
|---|---|---|
| id | uuid PK | |
| folder_id | uuid FK media_folders | nullable |
| kind | text | `image` `logo` `video` `audio` `font` |
| name | text | display name (renamable) |
| original_filename | text | never used to build paths |
| mime_type | text | sniffed from content |
| size_bytes | bigint | |
| sha256 | bytea U | content address → storage path |
| storage_disk, storage_path | text | |
| width, height | int | |
| duration_ms | bigint | video/audio |
| metadata | jsonb | ffprobe summary, alpha channel, codec |
| thumbnail_path | text | |
| status | text | `processing` `ready` `failed` |
| uploaded_by | uuid FK users | |
| timestamps, deleted_at | | |

IX `(folder_id)`, IX `(kind)`, GIN trigram IX on `name` for search.

---

## 4. Sources and destinations

### sources (reusable input library)
| column | type | notes |
|---|---|---|
| id | uuid PK | |
| name | text | |
| type | text | `hls` `rtmp` `file` `asset` `srt` (future) |
| url | text | for network types; credentials stripped into `secret_ciphertext` |
| media_asset_id | uuid FK | for `asset` type |
| secret_ciphertext, secret_key_version | | optional URL credentials |
| options | jsonb | timeout, reconnect settings, loop, headers allow-list |
| probe | jsonb | last ffprobe result: streams, codecs, resolution, fps |
| health_status | text | `unknown` `healthy` `degraded` `unreachable` |
| last_checked_at | timestamptz | |
| timestamps, deleted_at | | |

CHECK: exactly one of `url` / `media_asset_id` depending on `type`.

### destinations (reusable output endpoints)
| column | type | notes |
|---|---|---|
| id | uuid PK | |
| name | text | |
| platform | text | `telegram` `youtube` `custom_rtmp` `facebook` … |
| rtmp_url | text | validated `rtmp://` / `rtmps://` |
| stream_key_ciphertext | text | |
| stream_key_key_version | smallint | |
| stream_key_hint | text | last 4 chars, for display |
| encoding_profile_id | uuid FK | null = inherit broadcast profile |
| enabled | bool | |
| health_status | text | |
| last_error | text | redacted |
| last_error_at | timestamptz | |
| timestamps, deleted_at | | |

### encoding_profiles
`id PK, name U, is_system bool, video jsonb (codec, encoder, preset, profile, width, height, fps, bitrate, maxrate, bufsize, gop_seconds, pix_fmt), audio jsonb (codec, bitrate, sample_rate, channels, loudnorm), timestamps`

---

## 5. Broadcasts

### broadcasts
| column | type | notes |
|---|---|---|
| id | uuid PK | |
| name | text | |
| description | text | |
| status | text | `draft` `scheduled` `starting` `live` `reconnecting` `stopping` `stopped` `failed` — denormalized from the current run for fast listing |
| encoding_profile_id | uuid FK | |
| overlay_template_id | uuid FK | nullable |
| server_id | uuid FK streaming_servers | null = auto placement |
| output_strategy | text | `auto` `tee` `fanout` |
| recovery_policy | jsonb | max_attempts, backoff, reset_window, fallback behaviour |
| is_template | bool | broadcast templates |
| created_by | uuid FK users | |
| timestamps, deleted_at | | |

IX `(status)`, IX `(server_id)`.

### broadcast_sources
`id PK, broadcast_id FK, source_id FK, role text (primary|fallback|slate), priority int, options jsonb (start offset, loop)`
U `(broadcast_id, role, priority)`.

### broadcast_destinations
`id PK, broadcast_id FK, destination_id FK, enabled bool, encoding_profile_id FK (override), sort int`
U `(broadcast_id, destination_id)`.

### broadcast_runs (one execution)
| column | type | notes |
|---|---|---|
| id | uuid PK | also the `STREAMLY_RUN_ID` given to FFmpeg |
| broadcast_id | uuid FK | |
| server_id | uuid FK | |
| status | text | `starting` `live` `reconnecting` `stopping` `stopped` `failed` |
| trigger | text | `manual` `schedule` `recovery` `api` |
| triggered_by | uuid | user / schedule id |
| config_snapshot | jsonb | full resolved config **without secrets** — reproducible history |
| attempt | int | recovery attempt number |
| process_identity | jsonb | `{pid, start_ticks, boot_id}` per process |
| started_at, live_at, ended_at | timestamptz | |
| end_reason | text | `user_stop` `source_eof` `error` `schedule_end` `node_lost` |
| error | text | redacted |
| timestamps | | |

**U partial index** `(broadcast_id) WHERE status IN ('starting','live','reconnecting','stopping')` — the database guarantees one active run per broadcast.
IX `(server_id, status)`, IX `(broadcast_id, started_at DESC)`.

### broadcast_run_outputs (per-destination state in a run)
`id PK, run_id FK, destination_id FK, status text, bytes_sent bigint, reconnect_count int, connected_at, last_error, last_error_at`
U `(run_id, destination_id)`. Source of "destination reliability" analytics.

### broadcast_events (lifecycle, append-only)
`id bigint identity PK, broadcast_id FK, run_id FK nullable, type text (started, stopped, failed, source_lost, destination_lost, reconnecting, recovered, state_changed…), from_status, to_status, data jsonb, created_at`
IX `(broadcast_id, created_at DESC)`, IX `(type, created_at DESC)`.

### broadcast_logs (warnings and errors only; full logs are files)
`id bigint identity PK, run_id FK, level text, category text, message text (redacted), occurred_at`
IX `(run_id, occurred_at)`. Partitioned by month, 30-day retention.

### broadcast_statistics (time series, 10s buckets)
`run_id FK, bucket timestamptz, fps real, bitrate_kbps real, speed real, frames bigint, dropped_frames bigint, dup_frames bigint, PK(run_id, bucket)`
Partitioned by month; downsampled after 30 days.

---

## 6. Overlays

### overlay_templates
`id PK, name, description, canvas jsonb ({width, height, safe_area}), schema_version int, thumbnail_asset_id FK, is_system bool, timestamps, deleted_at`

### overlay_elements
| column | type | notes |
|---|---|---|
| id | uuid PK | |
| template_id | uuid FK overlay_templates ON DELETE CASCADE | |
| type | text | `image` `logo` `text` `background` `lower_third` `ticker` `scrolling_text` `clock` `date` `countdown` `shape` `frame` `watermark` `banner` |
| name | text | layer name |
| z_index | int | |
| x, y, width, height | real | canvas pixels |
| rotation, opacity | real | |
| visible, locked | bool | |
| asset_id | uuid FK media_assets **ON DELETE RESTRICT** | in-use assets cannot be deleted |
| props | jsonb | type-specific (font, colors, text, animation, ticker speed…) |
| timeline | jsonb | `{in_ms, out_ms, loop, enter: {type, ms}, exit: {…}}`, null = permanent |

U `(template_id, z_index)`. The editor saves a whole scene: elements are replaced inside one transaction. Normalized rows (rather than one JSON blob) are chosen so asset references are real foreign keys.

---

## 7. Scheduling

### broadcast_schedules
| column | type | notes |
|---|---|---|
| id | uuid PK | |
| broadcast_id | uuid FK | |
| kind | text | `once` `recurring` |
| timezone | text | IANA; recurrences evaluated in this zone (DST-correct) |
| starts_at | timestamptz | for `once` |
| rrule | text | RFC 5545 RRULE for `recurring` |
| duration_seconds | int | auto-stop; null = until stopped |
| next_run_at | timestamptz | precomputed; IX |
| last_triggered_at | timestamptz | |
| enabled | bool | |
| timestamps, deleted_at | | |

Claiming due schedules uses raw SQL `SELECT … WHERE enabled AND next_run_at <= now() FOR UPDATE SKIP LOCKED`, plus the scheduler's `OnOneServer()`. Starting goes through the same run creation, so the partial unique index on `broadcast_runs` prevents overlap.

### playlists · playlist_items
- `playlists(id PK, name, loop bool, timestamps, deleted_at)`
- `playlist_items(id PK, playlist_id FK, media_asset_id FK RESTRICT, position int, in_ms, out_ms)` U `(playlist_id, position)`
A playlist can be a broadcast source (`sources.type = 'playlist'` in Phase 6).

---

## 8. Settings and notifications

### system_settings
`key text PK (e.g. 'ffmpeg.defaults', 'broadcast.defaults', 'branding'), value jsonb, updated_by FK users, updated_at`
Each key has a Go struct + validator; unknown keys rejected.

### notification_channels
`id PK, type text (in_app, email, telegram, webhook), name, config_ciphertext text, config_key_version, enabled, timestamps`

### notification_rules
`id PK, event_type text, min_severity text, channel_id FK, throttle_seconds int, enabled`

### notifications (in-app inbox)
`id PK, user_id FK, type, severity, title, body, data jsonb, read_at, created_at`
IX `(user_id, read_at, created_at DESC)`.

---

## 9. Framework tables

Kept from the scaffold / Goravel: `migrations`, `jobs`, `failed_jobs` (the
`jobs` table is unused once the Redis queue driver is active, but harmless).

---

## 10. Relationship summary

```
users ─< user_roles >─ roles ─< role_permissions >─ permissions
broadcasts ─< broadcast_sources >─ sources ─? media_assets
broadcasts ─< broadcast_destinations >─ destinations ─? encoding_profiles
broadcasts ─< broadcast_runs ─< broadcast_run_outputs
                         ├─< broadcast_logs
                         └─< broadcast_statistics
broadcasts ─< broadcast_events · broadcast_schedules
broadcasts ─? overlay_templates ─< overlay_elements ─? media_assets
streaming_servers ─< server_heartbeats ; broadcast_runs >─ streaming_servers
media_folders ─< media_assets ; playlists ─< playlist_items >─ media_assets
```
