# Streamly

A live-streaming control room: manage FFmpeg broadcasts, sources, destinations
(Telegram, YouTube, any RTMP), overlays and streaming servers from one web panel.

Backend: Go + [Goravel](https://www.goravel.dev) v1.18 · PostgreSQL · Redis.
Frontend: React + TypeScript + Vite + Tailwind + shadcn/ui in `resources/frontend`.

- Architecture: [docs/architecture.md](docs/architecture.md)
- Database schema: [docs/database-schema.md](docs/database-schema.md)
- Roadmap: [docs/implementation-plan.md](docs/implementation-plan.md)
- API: [docs/api/openapi.yaml](docs/api/openapi.yaml)

## Installation

### 1. Local development

Requirements: Go 1.26+, Node 24+ with pnpm, Docker (for Postgres and Redis), FFmpeg.

```bash
git clone https://github.com/MrAhmedElkady/streamly.git && cd streamly
cp .env.example .env            # then set DEV_OWNER_EMAIL / DEV_OWNER_PASSWORD
./artisan key:generate
docker compose up -d            # Postgres on 127.0.0.1:5433, Redis on 127.0.0.1:6380
./artisan migrate
./artisan db:seed               # roles, permissions, and the dev owner (APP_ENV=local only)
go run .                        # API on http://127.0.0.1:3000 (or `air` for reload)
pnpm --dir resources/frontend install
pnpm --dir resources/frontend dev   # app on http://localhost:5173, proxies /api to :3000
```

Create a real owner (any environment):

```bash
./artisan streamly:create-owner --email you@example.com
```

### 2. Production server (Docker, one-time setup)

On a Linux server with Docker and the Compose plugin, with ports 80/443 open
and a DNS record pointing your domain at it:

```bash
sudo mkdir -p /opt/streamly && sudo chown $USER /opt/streamly && cd /opt/streamly
# Copy these four files from the repo's deploy/compose/ folder:
#   docker-compose.yml  Caddyfile  streamly.env.example  .env.example
cp streamly.env.example streamly.env   # APP_KEY (openssl rand -hex 16), APP_URL, DB_PASSWORD …
cp .env.example .env                   # DB_PASSWORD (same value), STREAMLY_DOMAIN
chmod 600 streamly.env .env
```

The image is private on GHCR, so log in once with a GitHub token that has
`read:packages`, then start the stack:

```bash
echo <token> | docker login ghcr.io -u <github-user> --password-stdin
docker compose up -d
docker compose exec streamly /app/streamly artisan migrate
docker compose exec streamly /app/streamly artisan db:seed --force --seeder RolesAndPermissionsSeeder
docker compose exec streamly /app/streamly artisan db:seed --force --seeder EncodingProfilesSeeder
docker compose exec -it streamly /app/streamly artisan streamly:create-owner
```

Open `https://<your domain>`. Caddy gets the TLS certificate automatically.
For a systemd install without Docker, see [docs/deployment.md](docs/deployment.md).

### 3. Automatic deploys (GitHub Actions)

[`.github/workflows/deploy.yml`](.github/workflows/deploy.yml) runs on every push to `main`:

1. **Tests**: frontend typecheck, tests and build; `go vet` and Go tests against Postgres and Redis.
2. **Image**: builds the Docker image and pushes it to `ghcr.io/mrahmedelkady/streamly`
   (tags `latest` and `sha-<commit>`).
3. **Deploy**: over SSH, uploads `docker-compose.yml` and `Caddyfile`, pulls the new
   image, restarts, runs migrations and seeders, and waits until the health check passes.

Pull requests run only the tests. To turn on deploys, create an SSH key for CI and
add its public half to the server:

```bash
ssh-keygen -t ed25519 -N "" -f streamly-deploy -C github-actions
ssh-copy-id -i streamly-deploy.pub <user>@<server>   # the user must be able to run docker
```

Then add these under **Settings → Secrets and variables → Actions**:

| Secret | Value |
|---|---|
| `DEPLOY_HOST` | Server address |
| `DEPLOY_USER` | SSH user (in the `docker` group) |
| `DEPLOY_SSH_KEY` | Contents of the private key `streamly-deploy` |
| `DEPLOY_PORT` | Optional, default `22` |
| `DEPLOY_PATH` | Optional, default `/opt/streamly` |

Without `DEPLOY_HOST` the deploy step is skipped. To redeploy without a new commit, use
**Actions → CI / Deploy → Run workflow**. To roll back, set
`STREAMLY_IMAGE=ghcr.io/mrahmedelkady/streamly:sha-<older commit>` in `/opt/streamly/.env`
and run `docker compose up -d`.

## Tests

```bash
go test ./app/... ./tests/...       # feature tests need `docker compose up -d`
pnpm --dir resources/frontend test
pnpm --dir resources/frontend typecheck
```

## Production build

```bash
pnpm --dir resources/frontend build   # output is embedded into the binary
go build -o streamly .
```

or `docker build -t streamly .` (FFmpeg included; configure with environment variables).

## License

MIT
