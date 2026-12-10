# Deploying Streamly

Streamly is one Go binary: the web panel, the API and the streaming engine.
Its data is one SQLite file, encrypted at rest with `DB_KEY` (Adiantum, pure
Go, no CGO). At runtime it needs only:

- **FFmpeg 6+** built with `libx264`, `librsvg`, `libfreetype`,
  `libharfbuzz` and `libfribidi`. The last two shape Arabic text in overlays.
  The Settings page shows what was detected.
- **fontconfig** and DejaVu Sans, the default overlay font, which covers Latin
  and Arabic.
- For HTTPS, a reverse proxy. The examples use Caddy, which obtains and
  renews certificates automatically.

There are three ways to run it:

| | Best for | Setup |
|---|---|---|
| [A. install.sh](#a-installsh-recommended) | A Linux server or VPS | One command, as root or with sudo |
| [B. Docker](#b-docker) | Hosts that already run containers | `docker run` or `docker compose` |
| [C. Manual systemd](#c-manual-systemd) | Custom layouts | Copy the binary and unit yourself |

## A. install.sh (recommended)

```bash
# as root
curl -fsSL https://github.com/MrAhmedElkady/streamly/releases/latest/download/install.sh | bash
# as a user with sudo
curl -fsSL https://github.com/MrAhmedElkady/streamly/releases/latest/download/install.sh | sudo bash
# with HTTPS on a domain (DNS must already point here; ports 80/443 free)
curl -fsSL https://github.com/MrAhmedElkady/streamly/releases/latest/download/install.sh | sudo bash -s -- --domain streamly.example.com
```

The installer checks the OS, architecture, systemd, memory, disk, ports and
FFmpeg's capabilities. It installs anything missing (apt, dnf/yum with EPEL +
RPM Fusion, pacman, zypper), verifies the release checksum, generates the
keys, creates the admin account and the `streamly` service, opens the firewall
port (ufw or firewalld), and waits for the health check. Run
`bash install.sh --help` for every option. When it is not run as root, it
re-runs itself with sudo.

What it creates:

| Path | Contents |
|---|---|
| `/opt/streamly/streamly` | the binary (linked as `/usr/local/bin/streamly`) |
| `/opt/streamly/install.sh` | the installer, for upgrades |
| `/etc/streamly/streamly.env` | settings, including `APP_KEY` and `DB_KEY` (root:streamly, 0640) |
| `/etc/streamly/credentials.txt` | the first admin password (root, 0600). Delete it after logging in |
| `/var/lib/streamly/streamly.db` | the encrypted database |
| `/var/lib/streamly/storage/` | media, fonts, overlays, run logs |
| `/var/lib/streamly/backups/` | database copies made before each upgrade (last five) |
| `/etc/systemd/system/streamly.service` | the service unit |
| `streamly-update.path`, `streamly-update.service`, `/usr/local/sbin/streamly-update` | the updater: the panel writes the wanted version to `/var/lib/streamly/update/request`; the path unit runs the updater as root, which runs `install.sh --upgrade` and writes `status.json` |
| `/var/log/streamly-install.log` | what the installer did |

Upgrades: from the panel (Settings → Updates), or
`sudo bash /opt/streamly/install.sh --upgrade [--version vX.Y.Z]`.
It backs up the database, replaces the binary, migrates, and checks health. If
the new version does not come up, it restores the previous binary and
database. `--uninstall` removes the service and binary and keeps the data;
add `--purge` to delete the data too.

Offline or private repository: copy `install.sh` and
`streamly-linux-<arch>.tar.gz` from a release to the server and run
`sudo bash install.sh --archive streamly-linux-amd64.tar.gz`, or set
`STREAMLY_GITHUB_TOKEN` so the installer can download from the private
release.

## B. Docker

```bash
docker run -d --name streamly --restart unless-stopped -p 3000:3000 \
  -v streamly:/app/storage -e STREAMLY_ADMIN_EMAIL=you@example.com \
  -e APP_URL=http://SERVER_IP:3000 ghcr.io/mrahmedelkady/streamly:latest
docker logs streamly | grep admin     # first admin password
```

The entrypoint generates `APP_KEY` and `DB_KEY` into `/app/storage/.keys` on
first start (environment values win), migrates, seeds, and creates the admin
once. Run other commands through it so the keys are loaded:
`docker exec -it streamly /app/entrypoint.sh artisan streamly:create-owner`.

`docker-compose.yml` in the repository runs the same container, plus Caddy for
HTTPS with `--profile https` and `STREAMLY_DOMAIN`. Behind Caddy, set
`APP_URL=https://<domain>` and `SESSION_SECURE=true`.

The image runs as an unprivileged user (uid 10001), has a `HEALTHCHECK` on
`/api/health/ready`, and needs `stop_grace_period: 45s` (set in the compose
file) so broadcasts stop cleanly.

## C. Manual systemd

```bash
# Binary: from a release (streamly-linux-amd64.tar.gz) or built yourself
pnpm --dir resources/frontend install && pnpm --dir resources/frontend build
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o streamly .

sudo useradd --system --home-dir /var/lib/streamly --shell /usr/sbin/nologin streamly
sudo install -D -m 0755 streamly /opt/streamly/streamly
sudo install -d -o streamly -g streamly -m 0750 /var/lib/streamly /var/lib/streamly/storage
sudo install -d -m 0750 -g streamly /etc/streamly
sudoedit /etc/streamly/streamly.env      # see Settings below; at least APP_KEY, DB_KEY, DB_DATABASE, APP_URL
sudo chgrp streamly /etc/streamly/streamly.env && sudo chmod 0640 /etc/streamly/streamly.env
sudo install -m 0644 deploy/systemd/streamly.service /etc/systemd/system/

sudo -u streamly sh -c 'set -a; . /etc/streamly/streamly.env; cd /var/lib/streamly; \
  /opt/streamly/streamly artisan streamly:setup && \
  /opt/streamly/streamly artisan streamly:create-owner'
sudo systemctl daemon-reload && sudo systemctl enable --now streamly
streamly healthcheck && echo healthy
```

For HTTPS, copy `deploy/caddy/Caddyfile` to `/etc/caddy/Caddyfile`, set your
domain, `systemctl reload caddy`, and set `APP_HOST=127.0.0.1`,
`STREAMLY_TRUSTED_PROXIES=127.0.0.1` and `SESSION_SECURE=true`.

The unit is hardened: `ProtectSystem=strict` with only `/var/lib/streamly`
writable, `NoNewPrivileges`, and a limited set of address families.
`KillMode=mixed` lets Streamly stop its own FFmpeg processes before systemd
cleans up.

## Settings

| Variable | Notes |
|---|---|
| `APP_KEY` | 32 characters (`openssl rand -hex 16`). **Encrypts stream keys. Back it up apart from the database, and never change it.** |
| `DB_KEY` | 64 hex characters (`openssl rand -hex 32`). **Encrypts the database file. Without it the database cannot be opened.** Required unless `APP_ENV` is `local` or `testing`. |
| `DB_DATABASE` | Path of the database file, e.g. `/var/lib/streamly/streamly.db`. Relative paths are relative to the app directory. |
| `APP_URL` | The public URL. WebSocket origin checks use its host. |
| `APP_HOST`, `APP_PORT` | Listen address. `0.0.0.0` for direct access, `127.0.0.1` behind a proxy. |
| `APP_ENV=production`, `APP_DEBUG=false` | |
| `SESSION_SECURE` | `true` when served over HTTPS (cookies only over HTTPS). |
| `SESSION_LIFETIME` | Minutes of inactivity before logout (default 120; the installer sets 720). Sessions are stored in the database and survive restarts. |
| `STREAMLY_TRUSTED_PROXIES` | The reverse proxy's address or range. Without it, `X-Forwarded-For` is ignored. |
| `STREAMLY_METRICS_TOKEN` | Enables `/metrics` (see Monitoring). |
| `STREAMLY_MAX_CONCURRENT_RUNS` | What this machine sustains at encoding speed ≥ 1.0. See `docs/load-test.md`. |
| `STREAMLY_EGRESS_ALLOW` | Private addresses that sources or destinations may reach. Empty blocks every private range, which is right for most installs. |
| `STREAMLY_PLAYLIST_MAX_MB` | Largest IPTV playlist the server downloads or accepts as an upload (default 2048). Saved lists are stored in `storage/iptv/`. |
| `STREAMLY_IPTV_MAX_CONNECTIONS` | Connections Streamly opens at once per IPTV account (default 1). Broadcasts take priority over previews and source checks. Raise it if your plan allows more. |
| `STREAMLY_SHARE_SOURCES` | Broadcasts of the same network source on one server share a single connection to it (default `true`). |
| `MAIL_*` | SMTP for email notifications (Settings → Server → Email server overrides it). |
| `STREAMLY_TELEGRAM_BOT_TOKEN` | Token of the Streamly Telegram bot (from @BotFather), if not set in Settings → Telegram (the panel's value wins). Needs outbound HTTPS to api.telegram.org. |
| `STREAMLY_REPO` | `owner/name` of the GitHub repository releases come from (updates). |
| `STREAMLY_GITHUB_TOKEN` | Read token for a private repository: update checks and downloads. |
| `STREAMLY_UPDATE_DIR` | Directory the updater watches (`/var/lib/streamly/update`). |

## Monitoring

- `GET /api/health/live`: the process is up. Use it for restart decisions.
- `GET /api/health/ready`: the database, cache and FFmpeg are fine and the
  process is not shutting down. Use it for load balancers.
- `streamly healthcheck [URL]`: exits 0 when the URL (default
  `http://127.0.0.1:3000/api/health/ready`) answers 2xx. Needs no keys.
- `GET /metrics`: Prometheus format, with `Authorization: Bearer
  $STREAMLY_METRICS_TOKEN`. The Caddyfiles block it publicly, so scrape it on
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

A restart of the control plane stops the runs on the local server and
restarts them on boot, a gap of about 5 s (see `docs/failure-drills.md`). When
broadcasts must survive upgrades, run them on an **agent** instead. The agent
owns its FFmpeg processes, keeps them streaming while the control plane is
away, and re-attaches when it reconnects.

Agents use the standalone `streamly-agent` binary
(`streamly-agent-linux-<arch>.tar.gz` in each release). It needs no database
or keys; only FFmpeg and network access to the control plane. An agent can
also run on the same machine as the control plane:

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

`streamly artisan streamly:backup --output FILE` writes a consistent copy of
the live database with `VACUUM INTO`. Streamly keeps running, and the copy is
encrypted with the same `DB_KEY`.

`deploy/backup/streamly-backup.sh` (for install.sh layouts) adds a tarball of
the storage directory (media, fonts, overlay assets; logs and partial uploads
are skipped) and SHA-256 checksums. It keeps 14 days by default:

```bash
sudo install -m 0755 deploy/backup/streamly-backup.sh deploy/backup/streamly-restore.sh /usr/local/sbin/
echo '15 3 * * * root /usr/local/sbin/streamly-backup.sh' | sudo tee /etc/cron.d/streamly-backup
```

Copy `/var/backups/streamly` off the machine. **The keys are not in the
backup**: keep `APP_KEY` and `DB_KEY` in your secret store.

To restore (stops and starts the service, and keeps the current database as
`streamly.db.before-restore`):

```bash
sudo /usr/local/sbin/streamly-restore.sh /var/backups/streamly/<stamp>
```

Broadcasts that were live when the backup was taken are treated as lost on
first boot and restarted according to their recovery policy.

Settings, sources, destinations (without stream keys) and overlay templates
can also be exported as JSON from Settings → Import & export. That is useful
for moving configuration between installations, but it is not a backup.

## Upgrading

- **install.sh:** `sudo bash /opt/streamly/install.sh --upgrade` (backup, migrate, health
  check, automatic rollback).
- **Docker:** pull the new image and recreate the container; the entrypoint migrates.
- **Manual:** back up, replace the binary, run `streamly artisan streamly:setup`, then
  `systemctl restart streamly`.

Local runs resume about 5 s after a restart; agent runs are not interrupted.
