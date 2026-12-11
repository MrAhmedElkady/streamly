# Streamly

A live-streaming control room: manage FFmpeg broadcasts, sources, destinations
(Telegram, YouTube, any RTMP), overlays and streaming servers from one web panel.

**One file runs everything.** The `streamly` binary contains the web panel, the
API and the streaming engine. Data lives in a single SQLite file encrypted at
rest. There is no PostgreSQL, Redis or Node to install; the only runtime
dependency is FFmpeg, and the installer sets that up for you.

Backend: Go + [Goravel](https://www.goravel.dev) v1.18 · SQLite (encrypted with Adiantum, pure Go).
Frontend: React + TypeScript + Vite + Tailwind + shadcn/ui, embedded in the binary.

- [Deployment guide](docs/deployment.md): every option in detail
- [Architecture](docs/architecture.md) · [Database schema](docs/database-schema.md) · [API](docs/api/openapi.yaml) · [Runbooks](docs/runbooks.md)

## Contents

- [Requirements](#requirements)
- [Install as root](#install-as-root)
- [Install with sudo](#install-with-sudo)
- [Install with Docker](#install-with-docker)
- [Installer options](#installer-options)
- [After installing](#after-installing)
- [Change the domain, HTTPS or port](#change-the-domain-https-or-port)
- [Upgrade, roll back, uninstall](#upgrade-roll-back-uninstall)
- [Back up](#back-up)
- [Automatic deploys from GitHub](#automatic-deploys-from-github)
- [Releases](#releases)
- [Development](#development)

## Requirements

| | |
|---|---|
| OS | Linux with systemd: Debian 11+, Ubuntu 20.04+, Fedora, RHEL/Rocky/Alma 8+, Arch, openSUSE. Or any OS with Docker. |
| CPU | amd64 or arm64 |
| Memory | 1 GB minimum. Each re-encoding broadcast uses 150–400 MB. |
| Disk | 2 GB free, plus space for your media |
| FFmpeg | 6 or newer with libx264, librsvg, libfreetype, libharfbuzz, libfribidi. **Installed automatically.** |
| Network | One TCP port for the panel (default 3000), or 80 and 443 with `--domain` |

## Install as root

On the server, as `root`:

```bash
curl -fsSL https://github.com/MrAhmedElkady/streamly/releases/latest/download/install.sh | bash
```

With a domain and automatic HTTPS (point the domain's DNS at the server first):

```bash
curl -fsSL https://github.com/MrAhmedElkady/streamly/releases/latest/download/install.sh | bash -s -- --domain streamly.example.com --email you@example.com
```

## Install with sudo

From a normal user with sudo rights, pipe into `sudo bash`:

```bash
curl -fsSL https://github.com/MrAhmedElkady/streamly/releases/latest/download/install.sh | sudo bash
```

Or download the script first, read it, and run it. It asks for sudo itself when it needs it:

```bash
curl -fsSLO https://github.com/MrAhmedElkady/streamly/releases/latest/download/install.sh
less install.sh
bash install.sh
```

### What the installer does

1. **Checks the system:** OS, CPU architecture, systemd, RAM, free disk, and access to GitHub.
2. **Checks and installs dependencies:** curl, tar, iproute2, FFmpeg, fontconfig
   and DejaVu fonts, using apt, dnf/yum (it enables EPEL + RPM Fusion on RHEL),
   pacman or zypper. It then checks that FFmpeg has the libraries Streamly needs
   and warns about any that are missing.
3. **Checks ports:** if port 3000 is taken, it says which program uses it and
   offers the next free port. With `--domain` it checks that 80 and 443 are free.
4. **Downloads the release** for your architecture and verifies its SHA-256 checksum.
5. **Installs:** a `streamly` system user, `/opt/streamly/streamly` (linked as
   `/usr/local/bin/streamly`), `/etc/streamly/streamly.env` with freshly
   generated `APP_KEY` and `DB_KEY`, and the encrypted database in `/var/lib/streamly`.
6. **Creates the admin account** with a random password, saved to
   `/etc/streamly/credentials.txt` (readable by root only).
7. **Creates and starts the `streamly` systemd service** (hardened: runs as its
   own user, read-only system, private /tmp). It opens the port in ufw or
   firewalld if one is active, and waits until the health check passes.
8. **Sets up the updater** so the panel can install new releases (Settings → Updates).
9. With `--domain`: installs Caddy and configures HTTPS for the domain.

At the end it prints the URL, the admin email and the password.

## Install with Docker

No installer needed: the image contains Streamly and FFmpeg.

```bash
docker run -d --name streamly --restart unless-stopped \
  -p 3000:3000 \
  -v streamly:/app/storage \
  -e STREAMLY_ADMIN_EMAIL=you@example.com \
  -e APP_URL=http://SERVER_IP:3000 \
  ghcr.io/mrahmedelkady/streamly:latest

docker logs streamly | grep "admin"      # the first admin password, printed once
```

On first start the container generates `APP_KEY` and `DB_KEY` into
`/app/storage/.keys`, creates the database, and creates the admin account. Everything
persistent is in the `streamly` volume. To use your own keys, set `APP_KEY`
(32 characters) and `DB_KEY` (64 hex characters) in the environment.

Run Streamly commands through the entrypoint, which loads the keys:

```bash
docker exec -it streamly /app/entrypoint.sh artisan streamly:create-owner
```

With Docker Compose (the repository's `docker-compose.yml`):

```bash
docker compose up -d                                  # http://SERVER:3000
STREAMLY_DOMAIN=streamly.example.com APP_URL=https://streamly.example.com SESSION_SECURE=true \
  docker compose --profile https up -d               # adds Caddy with automatic HTTPS
```

> The image is published to GitHub Container Registry. While the repository is
> private, log in first: `echo <token> | docker login ghcr.io -u <github-user> --password-stdin`
> (a token with `read:packages`).

## Installer options

```text
--domain NAME        Serve on https://NAME through Caddy (automatic TLS)
--port N             Port Streamly listens on (default 3000, or the next free one)
--email ADDRESS      Admin account email
--version vX.Y.Z     Release to install (default: latest)
--archive FILE       Install from a downloaded streamly-linux-<arch>.tar.gz (offline / CI)
--upgrade            Upgrade an existing install (also chosen automatically)
--uninstall          Remove the service and binary; keeps data and config
--purge              With --uninstall: also delete the data and configuration
--skip-deps          Do not install packages, only check them
-y, --yes            No questions; use defaults
-v, --verbose        Show every command's output
```

### Private repository

While the repository is private, its release files need a GitHub token with
read access (a fine-grained token with **Contents: Read-only** on this repository).
Either let the installer download with the token:

```bash
gh release download --repo MrAhmedElkady/streamly --pattern install.sh   # or download it from the release page
sudo STREAMLY_GITHUB_TOKEN=github_pat_xxx bash install.sh
```

or download `install.sh` and `streamly-linux-amd64.tar.gz` from the release page,
copy both to the server, and install offline:

```bash
sudo bash install.sh --archive streamly-linux-amd64.tar.gz
```

## After installing

```bash
systemctl status streamly          # service state
journalctl -u streamly -f          # live logs
sudo cat /etc/streamly/credentials.txt
streamly version
```

Change the admin password after the first login, then delete
`/etc/streamly/credentials.txt`. Settings are in `/etc/streamly/streamly.env`;
run `systemctl restart streamly` after editing it. See the
[deployment guide](docs/deployment.md#settings) for every setting.

Create another owner from the command line:

```bash
sudo -u streamly bash -c 'set -a; . /etc/streamly/streamly.env; cd /var/lib/streamly; streamly artisan streamly:create-owner'
```

## Using Streamly

### Stream an HLS link or IPTV channel

**Sources → Add source → HLS / HTTP**, then paste the link, for example a
`.m3u8` playlist or a plain HTTP stream from an IPTV provider. Streamly checks it
right away (resolution, frame rate, codecs). If the server requires them, open
**HTTP headers** and set a User-Agent or Referer. Then create a destination and
a broadcast that uses the source, and press **Go live**.

When a link is an HLS *master* playlist with several qualities, Streamly picks
the one quality that matches your output (for example 720p) before starting.
FFmpeg then downloads one stream instead of several, which matters a lot on a
slow connection.

### IPTV playlists (M3U)

**IPTV playlists → Add playlist** saves your provider's M3U list on the
server, from a link (your provider's `get.php?…type=m3u_plus` URL, for
example), an uploaded file, or pasted text. Lists of any size work, up to
`STREAMLY_PLAYLIST_MAX_MB` (2048 MB by default): a 400 MB list with 2 million
entries downloads and is sorted in under a minute, in the background, with
progress on the page.

Then browse it like a catalog: switch between **Live TV**, **Movies** and
**Series**, pick a group on the left, search, and page through the channels.
Tick channels (across pages) or use **Add whole group**, and each one becomes a
source with its name and the User-Agent or Referer from the playlist
(`#EXTVLCOPT` lines). Up to 200 channels per import; they are checked one at a
time, because many IPTV accounts allow only one connection. **Refresh**
downloads a link playlist again; the old copy stays browsable meanwhile.

Each channel has **Play** (watch it in the panel, a light 360p preview made
by the server) and **Copy link** (the full link, for VLC or another player).
Sources have **Play** too.

**One connection per IPTV account.** IPTV accounts usually allow a single
connection: a second one is refused or kicks the first off. Streamly counts
its own connections per account (recognized from the link:
`/live/USER/PASS/…`, `/USER/PASS/ID` or `?username=`) and stays within
`STREAMLY_IPTV_MAX_CONNECTIONS` (1 by default). A broadcast always wins:
starting one stops a preview of the same account first. A preview or a
source check while a broadcast uses the account is refused with a message
saying which broadcast holds it.

**Several broadcasts from one source.** Broadcasts of the same network source
(the same IPTV channel, HLS, RTMP or SRT link) on the same server share one
connection: the server opens the source once and feeds every broadcast's
encoder from it, so each broadcast keeps its own Studio overlays, profile and
destinations. Stopping one leaves the others on air; the shared connection
closes a few seconds after the last one stops. If the source drops, every
broadcast on it reconnects as usual. Set `STREAMLY_SHARE_SOURCES=false` to
give each broadcast its own connection again.

If the provider refuses a connection with HTTP 458 (or 456), the account's
connections are all in use by another player, app or broadcast; the error
says so.

Links that are plain MPEG-TS streams (common with IPTV panels, for example
`http://host/USER/PASS/123` with no extension) work as **HLS / HTTP** sources.

Everything on the page is also an API (`/api/v1/iptv-playlists`, see
`docs/api/openapi.yaml`): groups with counts, and channels page by page with
`?group=&kind=&search=&page=&per_page=`. Channel links are shown with the
account's username and password hidden. Saved lists live in
`storage/iptv/<id>.db`, encrypted with `DB_KEY`, and are left out of backups
(refresh or upload them again after a restore).

Free public channels are often unstable: a channel that is "Reachable" when
added can freeze later. The Studio preview tells you when a source stops
sending video.

### Studio

The Studio shows the chosen source as a smooth live preview behind your
overlay (a light 360p stream made on the server, started on demand and stopped
when you leave). It works over plain `http://SERVER_IP:3000` as well as HTTPS.

Image, logo, watermark and background layers have an **Upload image** button
(or drop a file on the image list); the image goes to the media library and is
picked right away.

**Saving goes on air by itself.** When a running broadcast uses the overlay,
saving changes to logos, images, shapes, borders, banners, lower thirds and
text goes on air within a few seconds, without a restart: editing, moving,
resizing, adding and deleting them all apply live. Streamly renders those
fixed layers into one picture that FFmpeg re-reads. Only changes to clocks,
dates, countdowns, tickers or layers with a timeline (appear, disappear,
fade) need a restart; the save tells you so, with a **Restart** button.

When the Studio's background is an IPTV source that a running broadcast is
using (the account allows one connection), the Studio shows that
broadcast's frames, one a second, instead of opening the source again.

The **On air** tab runs a broadcast without leaving the editor: go live, stop
or restart; watch bitrate, frame rate, speed and each destination; put this
overlay on the broadcast; change the **quality** (encoding profile) or the
**source** (both restart the broadcast, a few seconds off air). Overlay texts
that change live are there too.

Overlays are light on the CPU: the picture is composited at the output size
(a 1080p design on a 720p broadcast is drawn at 720p), a 50/60 fps source is
brought to the output frame rate first, and fixed layers are blended as small
pre-rendered pictures. On a typical overlay (logo, lower third, text, clock)
with a 50 fps source, encoding at 720p takes less than half the CPU it did.

### Notifications

Every account sets up its own alerts in **Settings → Notifications**: add a
Telegram chat, email addresses or a webhook, then tick the events to send —
a broadcast went live, stopped, lost its stream, recovered or failed; a
destination keeps failing; a source can't be reached; a schedule starts;
the plan ends in 3 days or has ended. Customers only hear about their own
broadcasts and plan. Staff channels can cover every account or only their
own, and can also get server alerts (server offline, CPU, memory, disk).
The bell menu always shows them.

Email uses the server's `MAIL_*` settings. Telegram needs a bot token from
@BotFather and a chat id, or nothing but the chat id when the server runs
the Streamly bot (below). Linking your chat to the bot creates this channel
for you.

### Telegram bot

One bot serves everyone on the server. The owner creates it with @BotFather
(`/newbot`) and pastes its token in **Settings → Telegram** (or sets
`STREAMLY_TELEGRAM_BOT_TOKEN`). Each person then presses **Link Telegram**
there and opens the bot (or sends it `/start CODE`); the one-time code lasts
15 minutes.

In the chat:

- `/status` shows what's on air; `/broadcasts` lists every broadcast. Tap one
  to see its status, source and destinations, and to **Start**, **Stop**
  (asks first) or **Restart** it.
- `/plan` shows the plan, expiry and usage; `/unlink` disconnects the chat.
- Alerts chosen in Settings → Notifications arrive in the same chat.

The bot acts as the linked user: it shows only their account's broadcasts
and lets them do only what their role allows. It answers in private chats
only, and works with long polling, so the server needs no public address.

### Remote control API

Everything the panel does is in the REST API under `/api/v1`, described in
[docs/api/openapi.yaml](docs/api/openapi.yaml). For scripts, bots and other
apps, make a token in **Settings → API tokens** and send it on every request:

```bash
TOKEN=stly_...
curl -H "Authorization: Bearer $TOKEN" https://streamly.example.com/api/v1/broadcasts
curl -X POST -H "Authorization: Bearer $TOKEN" https://streamly.example.com/api/v1/broadcasts/BROADCAST_ID/start
curl -X POST -H "Authorization: Bearer $TOKEN" https://streamly.example.com/api/v1/broadcasts/BROADCAST_ID/stop
```

No cookie or CSRF token is needed. A token acts as the user who made it and
sees the same accounts, limited to its access: **Control broadcasts** (see
everything, start/stop/restart), **Read only**, or **Full access**. Tokens
can never create tokens or manage accounts. The secret is shown once and
only a hash is stored; revoking one stops it immediately. The live-update
WebSocket `/ws` accepts the same header.

### API reference and AI agents (MCP)

The panel has a full API reference at **API and MCP** (`/api-docs`): every
endpoint grouped by area, the permission it needs, its request fields, a
ready-to-copy `curl`, example responses, and **Try it** to call it live (with
your session or a token). The raw description is at `/api/openapi.json`.

Streamly is also a **Model Context Protocol** server at `/mcp`, so AI agents
(Claude, Cursor and other MCP clients) can run your broadcasts in plain
words: what's on air, start/stop/restart, logs, add a source, create a
broadcast, schedules, live overlay text, analytics. Connect it with an API
token; the agent can do exactly what the token allows:

```bash
claude mcp add --transport http streamly https://streamly.example.com/mcp \
  --header "Authorization: Bearer stly_your_token"
```

### Accounts and plans

The first owner is account #1 and sees everything. Under **Accounts** the
owner creates more accounts:

- **Customer**: sees and runs only its own sources, destinations, broadcasts,
  Studio overlays, media and IPTV playlists, and only gets live updates and
  notifications about them. Customers always run on the main server.
- **Staff** (admin, operator, viewer, owner): see every account's data, with
  the permissions of their role.

A **plan** limits customers (0 = unlimited): broadcasts on air at once, saved
broadcasts, sources, destinations, media storage, highest quality (height in
pixels and video bitrate, checked against the encoding profiles at start) and
the length of a period. A new customer on a plan expires after one period;
**Renew** adds another. When an account expires, is disabled or deleted, its
broadcasts stop within a minute and it can't start new ones. Customers see
their plan, expiry and usage on the overview and in Settings → Account.

Existing data belongs to account #1 after upgrading.

**Teams.** Every account can have a team. In **Settings → Team** the account
holder (or a manager) adds people with their own email and password and a
role: **Manager** (everything in the account, including the team),
**Operator** (runs and edits broadcasts, sources and media) or **Viewer**
(watches only). Members share the account's data and plan; the plan can cap
the team size. Each member sets up their own alerts (Notifications,
Telegram) and API tokens, so everyone who turns alerts on gets them.
Account #1's team uses the staff roles (admin, operator, viewer). Disabling
or deleting an account signs its whole team out.

### GPU encoding (NVIDIA, Intel, AMD)

Streamly uses the server's graphics card when it has one. **Settings →
Hardware** shows the cards it found and which GPU encoders and decoders
actually work on this machine (each is tried with a short encode; being
compiled into FFmpeg isn't enough). With **Encode on: Automatic** (the
default), every profile made for the CPU (x264/x265) encodes on the best
working GPU instead (NVIDIA NVENC, Intel Quick Sync, VAAPI or AMD AMF) at
the same size, frame rate and bitrate, so one server carries many more
broadcasts. The source can be decoded on the GPU too (CUDA, Quick Sync,
VAAPI); overlays keep working. If a broadcast fails because of the GPU (a
driver error, NVIDIA's session limit on GeForce cards), its next attempts
run on the CPU for 30 minutes. The Servers page shows the GPU, NVENC and
NVDEC load of NVIDIA cards.

- **NVIDIA:** install the NVIDIA driver (`nvidia-smi` must work); Ubuntu's
  and Debian's FFmpeg include NVENC.
- **Intel / AMD:** the VA-API driver (`intel-media-va-driver` or
  `mesa-va-drivers`); `install.sh` adds the `streamly` user to the `video`
  and `render` groups.
- **Docker:** see the GPU lines in `docker-compose.yml`.

### Telegram and other RTMP destinations

`End of file` from an RTMP server means it closed the connection. For
Telegram, start the live stream in the app first (**Stream with… → Start
streaming**), and copy a fresh server URL and stream key each time you revoke
them. A source that delivers video too slowly (speed well below 1.0× in the
log) also makes the server give up; the log of the run shows the speed.

## Change the domain, HTTPS or port

From the panel: **Settings → Server → Address and HTTPS** (owner). Enter a
domain to serve Streamly at `https://domain` with a free, auto-renewed
certificate (Caddy), or leave it empty for `http://IP:PORT`, and/or change
the port. Point the domain's DNS A record at the server first; ports 80 and
443 must be open. Like updates, the panel only writes a request: root
validates it, runs `install.sh --reconfigure`, restarts Streamly and goes
back to the previous address by itself if the panel doesn't come back
healthy. Broadcasts reconnect within seconds.

The same from a shell:

```bash
sudo bash /opt/streamly/install.sh --reconfigure --domain live.example.com
sudo bash /opt/streamly/install.sh --reconfigure --port 3100
sudo bash /opt/streamly/install.sh --reconfigure --no-domain
```

**Email (SMTP)** for alerts is set in **Settings → Server → Email server**:
saved encrypted in the database and applied at once (no restart), with a
**Send me a test email** button. It overrides the `MAIL_*` environment.

Installs from before this release get the panel's address settings after
their next update (the update installs the new root helper).

## Upgrade, roll back, uninstall

**From the panel:** Settings → **Updates** shows the installed and the latest
version with its release notes. **Update** installs it the same way as the
command below (database backup, health check, automatic rollback), and the
panel reloads on the new version. For a private repository, set
`STREAMLY_GITHUB_TOKEN` in `/etc/streamly/streamly.env` (the installer does it
when you install with that variable set).

**From the command line:**

```bash
sudo bash /opt/streamly/install.sh --upgrade                  # latest release
sudo bash /opt/streamly/install.sh --upgrade --version v1.2.0 # a specific one
```

An upgrade stops the service, **backs up the database** to
`/var/lib/streamly/backups/` (it keeps the last five), installs the new binary,
migrates and restarts. If the new version does not become healthy, the
installer **restores the previous binary and database automatically**.

```bash
sudo bash /opt/streamly/install.sh --uninstall           # keeps data and config
sudo bash /opt/streamly/install.sh --uninstall --purge   # deletes everything
```

Docker: `docker pull ghcr.io/mrahmedelkady/streamly:latest && docker rm -f streamly`, then
run the same `docker run` again. The volume keeps the data, and migrations run on start.

## Back up

### More streaming servers (one command each)

The panel can run broadcasts on other Linux machines (amd64 or ARM): each one
runs the small **Streamly agent**, connects out to the panel (no open ports
needed on it) and is controlled from **Servers** — which broadcasts run there,
its CPU/memory/network, updates and removal.

1. In the panel: **Servers → Add server**, give it a name (optional).
2. On the new machine, paste the command it shows, as root:

   ```bash
   curl -fsSL https://github.com/MrAhmedElkady/streamly/releases/download/vX.Y.Z/install.sh \
     | sudo bash -s -- --agent --server http://PANEL:3000 --token stk_… --name edge-1 --version vX.Y.Z
   ```

   It installs FFmpeg and the agent, connects it to the panel and keeps it
   running as a service (`streamly-agent`). The machine shows up in Servers
   within seconds. The token works once, for 30 minutes.
3. Pick that server on a broadcast (Broadcast → Server).

**Updating:** when the panel is updated, each server shows **Update to vX.Y.Z**:
the agent downloads the same release, checks it against the release's
checksums and restarts (stop its broadcasts first). By hand:
`sudo bash /opt/streamly-agent/install.sh --agent --upgrade`.

**Removing:** Servers → Remove, then on that machine
`sudo bash /opt/streamly-agent/install.sh --agent --uninstall --purge`.

**Offline?** On that machine: `sudo systemctl restart streamly-agent`, and
`journalctl -u streamly-agent -n 50` for the reason.

Good to know:
- The agent fetches the broadcast's source itself, from its own network. An
  IPTV line locked to a country (`FORCED_COUNTRY`) only works on agents in that
  country.
- `streamly-agent` is the agent; `streamly` is the panel. On a machine that
  has the panel, `streamly enroll …` (or `streamly agent enroll …`) works too.
- Use https for the panel (Settings → Server) when agents are on other
  networks: stream keys travel over that connection.
- In a container without systemd: download `streamly-agent-linux-<arch>.tar.gz`,
  run `streamly-agent enroll --server URL --token TOKEN` once, then keep
  `streamly-agent run` running from your start script.

### Move to another server (server to server)

The easiest way to move: the new server copies the old one by itself.

1. On the **old** server: **Settings → Backup → Let another server copy this
   one → Make a migration key**. Copy the key (`smig_…`, shown once, valid 24
   hours; revoke it any time under API tokens).
2. On the **new** server (installed, same Streamly version or newer):
   **Settings → Backup → Move from another server**. Enter the old server's
   address (`203.0.113.10:3000`, or `https://panel.example.com`) and the
   key, **Connect**, check what it has, type `MOVE`.

It copies everything a full backup has, with the media files, and **every
IPTV playlist in full** — uploaded ones too, however big — straight from the
old server (not from the provider). Then you sign in with an account from
the old server; the playlists keep copying in the background with their
progress in the same card. This server's previous data is kept as a copy in
`/var/lib/streamly/backups`.

The key never crosses the network: every request is signed with it
(HMAC-SHA256 over the method, path, time and a one-time nonce) and every
answer is encrypted with a key derived from it and that nonce (scrypt +
AES-256-GCM), so the copy is private and tamper-proof both ways, even over
plain HTTP. The two servers' clocks must agree within 5 minutes. Stop
broadcasts on the new server first; remote streaming servers aren't moved.

### Full backup from the panel (move to another server)

**Settings → Backup** (owner) downloads one encrypted `.stbk` file with
everything in the panel: accounts and their passwords, teams, plans, API
tokens, settings (including the Telegram bot and the email server), sources,
destinations with their stream keys, broadcasts, schedules, Studio overlays,
alert channels and Telegram links, optionally the media files, and
optionally the IPTV playlists added by URL as their link (they download
again on restore). It is encrypted with a passphrase you choose
(scrypt + AES-256-GCM); Streamly doesn't keep the passphrase.

**Restore** in the same tab: upload the file, enter the passphrase, check the
summary, type `RESTORE`. It replaces everything (stop broadcasts first),
keeps a copy of the current database in `/var/lib/streamly/backups`, and
signs everyone out. Not included: run history, logs, statistics, the audit
log, remote streaming servers (broadcasts come back on the main server) and
uploaded IPTV playlist files.

From a shell (big media libraries, or moving servers):

```bash
sudo -u streamly STREAMLY_BACKUP_PASSPHRASE='…' /opt/streamly/streamly artisan streamly:export --media --iptv --output /tmp/streamly.stbk
sudo -u streamly STREAMLY_BACKUP_PASSPHRASE='…' /opt/streamly/streamly artisan streamly:restore --file /tmp/streamly.stbk --yes && sudo systemctl restart streamly
```


Three things matter. Back them up to another machine:

| What | Where (install) | Where (Docker) |
|---|---|---|
| Keys: `APP_KEY`, `DB_KEY` | `/etc/streamly/streamly.env` | `/app/storage/.keys` in the volume |
| Database (encrypted) | `/var/lib/streamly/streamly.db` | `/app/storage/streamly.db` |
| Media, fonts, overlays | `/var/lib/streamly/storage/` | `/app/storage/app/` |

**Keep the keys apart from the database copies.** Without `DB_KEY` the database
cannot be opened, and without `APP_KEY` the stream keys inside it cannot be
decrypted.

A consistent, encrypted copy of the database, while Streamly keeps running:

```bash
sudo -u streamly bash -c 'set -a; . /etc/streamly/streamly.env; cd /var/lib/streamly; streamly artisan streamly:backup --output /var/lib/streamly/backups/manual.db'
docker exec streamly /app/entrypoint.sh artisan streamly:backup --output /app/storage/backups/manual.db   # Docker
```

[`deploy/backup/streamly-backup.sh`](deploy/backup/streamly-backup.sh) backs up the
database and media on a schedule (cron), and `streamly-restore.sh` restores them.

## Automatic deploys from GitHub

[`.github/workflows/ci.yml`](.github/workflows/ci.yml) tests every push and pull
request. Every push to `main` also builds the binary and deploys it with
`install.sh`: the first deploy installs, later ones upgrade with backup and
rollback. To turn deploys on, add these repository secrets
(**Settings → Secrets and variables → Actions**):

| Secret | Value |
|---|---|
| `DEPLOY_HOST` | Server address |
| `DEPLOY_USER` | `root`, or a user with passwordless sudo |
| `DEPLOY_SSH_KEY` | A private key whose public half is in that user's `~/.ssh/authorized_keys` |
| `DEPLOY_PORT` | Optional, default `22` |

```bash
ssh-keygen -t ed25519 -N "" -f streamly-deploy -C github-actions
ssh-copy-id -i streamly-deploy.pub root@SERVER       # then paste streamly-deploy into DEPLOY_SSH_KEY
```

Without `DEPLOY_HOST` the deploy step is skipped.

## Releases

Push a version tag; [`.github/workflows/release.yml`](.github/workflows/release.yml)
tests, builds and publishes:

```bash
git tag v1.0.0 && git push origin v1.0.0
```

| Asset | Contents |
|---|---|
| `streamly-linux-amd64.tar.gz`, `streamly-linux-arm64.tar.gz` | the `streamly` binary + `install.sh` |
| `streamly-agent-linux-{amd64,arm64}.tar.gz` | the agent for remote streaming servers |
| `install.sh`, `checksums.txt` | installer and SHA-256 sums |
| `ghcr.io/mrahmedelkady/streamly:1.0.0`, `:1.0`, `:latest` | Docker image (amd64 + arm64) |

## Development

Requirements: Go 1.26+, Node 24+ with pnpm, FFmpeg. No database server: the dev
database is `storage/streamly.db`.

```bash
cp .env.example .env              # set DEV_OWNER_EMAIL / DEV_OWNER_PASSWORD
# DB_KEY before anything else: the first artisan command creates the database
# file, encrypted with whatever DB_KEY is at that moment (optional in development).
sed -i "s/^DB_KEY=.*/DB_KEY=$(openssl rand -hex 32)/" .env
./artisan key:generate
./artisan streamly:setup          # migrate + roles, permissions, encoding profiles
./artisan db:seed                 # also creates the dev owner from DEV_OWNER_*
go run .                          # API on http://127.0.0.1:3000 (or `air` for reload)
pnpm --dir resources/frontend install
pnpm --dir resources/frontend dev # http://localhost:5173, proxies /api to :3000
```

Tests:

```bash
go test ./...                         # uses the dev database; run streamly:setup first
pnpm --dir resources/frontend test
pnpm --dir resources/frontend typecheck
shellcheck install.sh
```

Build the single binary yourself:

```bash
pnpm --dir resources/frontend build   # embedded into the binary
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X streamly/internal/buildinfo.Version=dev" -o streamly .
```

## License

MIT
