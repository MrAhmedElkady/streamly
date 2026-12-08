# Deploying Streamly

Streamly is a single Go binary with the web app embedded. It needs:

- **PostgreSQL 15+** (tested on 17)
- **Redis 7+** (tested on 8): sessions, rate limits and realtime fan-out
- **FFmpeg 6+** built with `libx264`, `librsvg`, `libfreetype`,
  `libharfbuzz` and `libfribidi`. The last two shape Arabic text in overlays.
  The Settings page shows what was detected.
- **fontconfig** and at least DejaVu Sans, the default overlay font, which
  covers Latin and Arabic.
- A reverse proxy for TLS. The examples use Caddy, which obtains and renews
  certificates automatically.

There are two supported layouts: Docker Compose, which is the quickest, and
systemd on a host, which suits a dedicated streaming machine. The files are
in `deploy/`.

## Option A: Docker Compose

```bash
cd deploy/compose
cp streamly.env.example streamly.env      # fill in APP_KEY, APP_URL, DB_PASSWORD …
cp .env.example .env                      # DB_PASSWORD (same value), STREAMLY_DOMAIN
# Uses the CI image from GHCR (docker login ghcr.io first). To build locally instead:
#   docker build -t streamly:local ../.. && echo STREAMLY_IMAGE=streamly:local >> .env
docker compose up -d
docker compose exec streamly /app/streamly artisan migrate
docker compose exec streamly /app/streamly artisan db:seed --force --seeder RolesAndPermissionsSeeder
docker compose exec streamly /app/streamly artisan db:seed --force --seeder EncodingProfilesSeeder
docker compose exec -it streamly /app/streamly artisan streamly:create-owner
```

Once the server is set up, every push to `main` deploys automatically through
`.github/workflows/deploy.yml`; the README lists the secrets it needs.

The image runs as an unprivileged user (uid 10001). It has a `HEALTHCHECK`
on `/api/health/ready` (`streamly healthcheck`), and gives runs 45 s to stop
cleanly (`stop_grace_period`).

## Option B: systemd

```bash
# 1. Build (or copy the binary from CI)
cd resources/frontend && pnpm install && pnpm build && cd ../..
go build -trimpath -ldflags "-s -w" -o streamly .
go build -trimpath -ldflags "-s -w" -o streamly-agent ./cmd/streamly-agent   # for agent machines

# 2. Install
sudo useradd --system --home /var/lib/streamly --shell /usr/sbin/nologin streamly
sudo install -D -m 0755 streamly /opt/streamly/streamly
sudo install -d -o streamly -g streamly -m 0750 /var/lib/streamly /var/lib/streamly/storage
sudo install -D -m 0640 -g streamly deploy/compose/streamly.env.example /etc/streamly/streamly.env
sudoedit /etc/streamly/streamly.env    # DB_HOST=127.0.0.1, REDIS_HOST=127.0.0.1, APP_KEY …
sudo install -m 0644 deploy/systemd/streamly.service /etc/systemd/system/

# 3. Database
sudo -u postgres createuser streamly -P && sudo -u postgres createdb -O streamly streamly
sudo -u streamly sh -c 'set -a; . /etc/streamly/streamly.env; cd /var/lib/streamly; \
  /opt/streamly/streamly artisan migrate && \
  /opt/streamly/streamly artisan db:seed --force --seeder RolesAndPermissionsSeeder && \
  /opt/streamly/streamly artisan db:seed --force --seeder EncodingProfilesSeeder'
sudo -u streamly sh -c 'set -a; . /etc/streamly/streamly.env; cd /var/lib/streamly; /opt/streamly/streamly artisan streamly:create-owner'

# 4. Start
sudo systemctl daemon-reload && sudo systemctl enable --now streamly
curl -s http://127.0.0.1:3000/api/health/ready
```

Then put Caddy in front: copy `deploy/caddy/Caddyfile` to `/etc/caddy/Caddyfile`,
set your domain, and run `systemctl reload caddy`. Set
`STREAMLY_TRUSTED_PROXIES=127.0.0.1` so rate limits and audit logs see real
client addresses.

The unit is hardened: `ProtectSystem=strict`, with only `/var/lib/streamly`
writable, plus `NoNewPrivileges` and a limited set of address families.
`KillMode=mixed` lets Streamly stop its own FFmpeg processes before systemd
cleans up.

## Required settings

| Variable | Notes |
|---|---|
| `APP_KEY` | 32 characters (`openssl rand -hex 16`). **Encrypts stream keys. Back it up apart from the database. Losing it means re-entering every stream key.** |
| `APP_URL` | The public HTTPS URL. WebSocket origin checks use its host. |
| `APP_ENV=production`, `APP_DEBUG=false` | |
| `SESSION_SECURE=true` | Cookies only over HTTPS. |
| `DB_*`, `REDIS_*` | Connection settings. |
| `STREAMLY_TRUSTED_PROXIES` | The reverse proxy's address or range. Without it, `X-Forwarded-For` is ignored. |
| `STREAMLY_METRICS_TOKEN` | Enables `/metrics` (see Monitoring). |
| `STREAMLY_MAX_CONCURRENT_RUNS` | What this machine sustains at encoding speed ≥ 1.0. See `docs/load-test.md`. |
| `STREAMLY_EGRESS_ALLOW` | Private addresses that sources or destinations may reach. Empty blocks every private range, which is right for most installs. |

## Monitoring

- `GET /api/health/live`: the process is up. Use it for restart decisions.
- `GET /api/health/ready`: database, Redis and FFmpeg are fine and the
  process is not shutting down. Use it for load balancers.
- `GET /metrics`: Prometheus format, with `Authorization: Bearer
  $STREAMLY_METRICS_TOKEN`. The Caddyfile blocks it publicly, so scrape it on
  the private address:

```yaml
scrape_configs:
  - job_name: streamly
    authorization: { credentials: "<STREAMLY_METRICS_TOKEN>" }
    static_configs: [{ targets: ["10.0.0.5:3000"] }]
rule_files: ["/etc/prometheus/streamly-alerts.yml"]   # deploy/prometheus/alerts.yml
```

Each alert links to a section of `docs/runbooks.md`.

## Zero-gap restarts

A control-plane restart stops the runs on the local server and restarts them
on boot, which means a gap of about 5 s (see `docs/failure-drills.md`). When
broadcasts must survive upgrades of the control plane, run them on an
**agent** instead. The agent owns its FFmpeg processes, keeps them streaming
while the control plane is away, and re-attaches when it reconnects.

Agents use the standalone `streamly-agent` binary. It needs no database,
Redis or `APP_KEY`; only FFmpeg and network access to the control plane. An
agent can also run on the same machine as the control plane:

```bash
sudo install -m 0755 streamly-agent /opt/streamly/streamly-agent
sudo install -d -o streamly -g streamly /var/lib/streamly-agent
sudo -u streamly /opt/streamly/streamly-agent enroll \
  --config /var/lib/streamly-agent/config.json \
  --server https://streamly.example.com --token <Servers → Add server>
sudo install -m 0644 deploy/systemd/streamly-agent.service /etc/systemd/system/
sudo systemctl enable --now streamly-agent
```

Then assign broadcasts to that server (Broadcast → Server). Upgrade the agent
itself only between broadcasts: restarting it stops its runs.

## Backup and restore

`deploy/backup/streamly-backup.sh` writes a `pg_dump` (custom format) and a
tarball of the storage directory (media, fonts, overlay assets; logs and
partial uploads are skipped), plus SHA-256 checksums. It keeps 14 days by
default. Run it from cron or a systemd timer:

```bash
# /etc/cron.d/streamly-backup
15 3 * * * streamly PGHOST=127.0.0.1 PGUSER=streamly PGDATABASE=streamly PGPASSFILE=/var/lib/streamly/.pgpass \
  STREAMLY_STORAGE=/var/lib/streamly/storage BACKUP_DIR=/var/backups/streamly /opt/streamly/deploy/backup/streamly-backup.sh
```

The database dump is consistent while Streamly runs. Copy `BACKUP_DIR` off the
machine. **`APP_KEY` is not in the backup**: keep it in your secret store.

To restore, stop Streamly, create an empty database, and then:

```bash
PGHOST=… PGUSER=streamly PGDATABASE=streamly deploy/backup/streamly-restore.sh /var/backups/streamly/<stamp>
```

The script checks the checksums and refuses to write into a database that
already holds Streamly tables. Start Streamly with the same `APP_KEY`. On
first boot, broadcasts that were live when the backup was taken are treated
as lost and restarted according to their recovery policy. If that is not what
you want, stop them right after boot.

Settings, sources, destinations (without stream keys) and overlay
templates can also be exported as JSON from Settings → Import & export. That
is useful for moving configuration between installations, but it is not a
backup.

## Upgrading

1. Back up (above).
2. Replace the binary or image.
3. Run `streamly artisan migrate`. Migrations are forward-only in production;
   each has a `Down` for development.
4. `systemctl restart streamly`. Local runs resume after about 5 s; agent
   runs are not interrupted.
