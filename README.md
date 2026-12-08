# Streamly

A live-streaming control room: manage FFmpeg broadcasts, sources, destinations
(Telegram, YouTube, any RTMP), overlays and streaming servers from one web panel.

Backend: Go + [Goravel](https://www.goravel.dev) v1.18 · PostgreSQL · Redis.
Frontend: React + TypeScript + Vite + Tailwind + shadcn/ui in `resources/frontend`.

- Architecture: [docs/architecture.md](docs/architecture.md)
- Database schema: [docs/database-schema.md](docs/database-schema.md)
- Roadmap: [docs/implementation-plan.md](docs/implementation-plan.md)
- API: [docs/api/openapi.yaml](docs/api/openapi.yaml)

## Requirements

Go 1.26+, Node 24+ with pnpm, Docker (for Postgres and Redis in development), FFmpeg.

## Development

```bash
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
