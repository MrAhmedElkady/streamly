# Streamly — Phased Implementation Plan

Status: Phase 1 proposal · 2026-12-08
Each phase ends with something that runs, is tested, and is demoable. No phase
ships mocked backend behaviour in the UI.

---

## Phase 1 — Research & architecture ✅ (this document set)

- [x] Inspect installed Goravel version and capabilities (v1.18.1)
- [x] Evaluate `goravel/inertia` → rejected in favour of SPA + REST + WS (see architecture §2)
- [x] Architecture, schema, plan
- [x] Review: SPA + REST + WS approved (2026-12-08)

---

## Phase 2 — Foundation ✅ (2026-12-08)

Done as listed below, with these notes:
- Module renamed to `streamly`; gRPC and the AI/OpenAI provider removed.
- Session guard + CSRF + login throttling + RBAC (`authz` catalog → seeder → `Can()` middleware and `Gate.Before`) + audit log.
- Dev Postgres/Redis run in Docker on 5433/6380 so they don't collide with local services.
- Frontend types are hand-written in `src/types/api.ts` for now; generation from `docs/api/openapi.yaml` is wired in Phase 3, when the API grows.
- `oxlint` crashes on this machine with "Illegal instruction" (prebuilt binary vs. CPU); lint is not yet enforced.
- Main JS bundle is ~714 kB (221 kB gzip); route-level code splitting comes with the first heavy page (Studio/Analytics).


Backend
1. Rename module `goravel` → `streamly`; bump `go` directive to 1.26; set
   `APP_NAME`, generate `APP_KEY`.
2. Install `goravel/redis`; switch cache, session and queue to Redis.
3. Remove unused providers/config (gRPC, AI/OpenAI, mail stays for notifications).
4. Migrations: extensions (`citext`, `pg_trgm`), users, roles, permissions,
   api_tokens, audit_logs, system_settings. Seeders for roles/permissions and a
   first owner (`./artisan streamly:create-owner`, no hardcoded password).
5. Auth: session guard, login/logout/me, CSRF endpoint, login throttling,
   permission middleware + `Gate.Before` RBAC.
6. API conventions: `/api/v1`, error envelope `{error: {code, message, fields}}`,
   request-id middleware, structured JSON logging, cursor pagination helper.
7. OpenAPI document skeleton + TS type generation script.
8. `docker-compose.yml` for Postgres + Redis (dev), `.env.example` updated.

Frontend
9. `resources/frontend`: Vite, React, TS (strict), Tailwind, shadcn/ui init,
   ESLint, Vitest; dev proxy to `:3000`.
10. Design system: tokens (color, type scale, spacing, radius, shadow, status),
    themes (dark / light / system), accent picker, density, customized
    shadcn components (Button, Input, Table, Dialog, Sheet, Badge, StatusDot…).
11. App shell: collapsible sidebar, top bar, command palette, responsive nav,
    routes for all sections with empty states.
12. Auth pages + session handling; API client with CSRF; WS client skeleton.
13. Production build embedded and served by Goravel with SPA fallback.

Exit: log in, navigate the full shell in both themes, `go test` + `pnpm test` green.

---

## Phase 3 — Broadcast core (single node) ✅ (2026-12-08)

Done, verified end to end against a local RTMP receiver (FFmpeg `-listen 1`) with a
live HLS source: go live, key redaction, destination failure → automatic recovery,
graceful restart → automatic recovery, crash → orphan killed → recovery, stop.
Notes:
- Spike results: [docs/spikes/2026-12-08-ffmpeg-6.1.5.md](spikes/2026-12-08-ffmpeg-6.1.5.md).
  FFmpeg ignores `https_proxy`; HTTPS goes through `http_proxy` as CONNECT.
- Multiple destinations use `tee` with `onfail=ignore` for now; the Go fan-out is Phase 4.
- The global Goravel request timeout is disabled (its buffered writer breaks WebSocket
  hijacking); API routes use `middleware.Deadline(60s)` instead.
- API timestamps are UTC without an offset (`YYYY-MM-DD HH:MM:SS`, Goravel's carbon
  format); the SPA parses them with `parseTime`. Switching models to RFC 3339 is open.
- Probes run in a bounded in-process worker, not the queue; periodic health checks come
  with the scheduler in Phase 6.
- `docs/api/openapi.yaml` still only covers auth/system; the new endpoints need adding.
- Dev: `STREAMLY_EGRESS_ALLOW=127.0.0.1` in `.env` lets local test servers through the SSRF guard.


0. **Spike (1–2 days)**: confirm on this FFmpeg 6.1.5 build — HTTPS HLS through
   the egress proxy (CONNECT), `-progress pipe:3`, `drawtext textfile reload=1`,
   tee `onfail=ignore`, RTMPS output. Results recorded in `docs/spikes/`.
1. `internal/ffmpeg`: capability detection (version, encoders, protocols, trial
   encode), ffprobe wrapper (via Goravel Process facade with timeouts),
   argument builder with escaping + tests, progress parser, stderr classifier
   and redactor.
2. `internal/security`: SSRF policy + egress proxy, SecretBox.
3. Sources module: CRUD, validate, probe, health check job.
4. `internal/process`: executor, supervisor, process identity, graceful stop,
   reconciliation loop (startup + every 30s).
5. `internal/broadcast`: state machine, run creation with transactional
   locking + partial unique index, recovery policy.
6. `internal/node`: `Node` interface + `LocalNode`.
7. Broadcasts module: CRUD, duplicate, start/stop/restart; encoding profiles;
   single RTMP destination.
8. Realtime hub: `/ws`, topics, Redis bridge, throttling; broadcast detail page
   with live status, metrics and log terminal (filter, search, pause, copy,
   download).

Exit: create a broadcast from an HLS URL or MP4, start it to a local RTMP
server (e.g. `mediamtx` in docker-compose for testing), watch live metrics,
kill FFmpeg by hand and see recovery, restart the app and see orphans
reconciled. Integration tests run real FFmpeg against `lavfi` test sources.

---

## Phase 4 — Destinations ✅ (2026-12-08)

Done. Verified with two local RTMP receivers on one broadcast: killing one put only that
destination into "reconnecting" (the broadcast and the other destination stayed live), and
it reconnected by itself when its receiver returned; the UI updated live without refresh.
Covered by `TestFanoutIsolatesDestinations` with real FFmpeg.
Notes:
- `auto` strategy: one destination → direct output; several → fan-out. `tee` stays
  available; `fanout` forces independent pushers even for one destination.
- Destinations sharing a profile share an encoder; a broadcast may use up to 3 profiles
  (each is a separate encoder that pulls the source again — `split` in one graph is a later
  optimization).
- A pusher that (re)joins mid-stream starts before the next keyframe; viewers recover at
  that keyframe (2 s GOP in the built-in profiles).
- "Send test" really publishes 5 s to the platform; the UI says so before sending.
- The stream key is in each pusher's argv (same limitation as before; see architecture §10).


1. Destinations library: platforms (Telegram, YouTube, custom RTMP/RTMPS),
   encrypted write-only stream keys, test-connection action.
2. Output planner: profile grouping, `tee` vs `fanout` strategies.
3. Fan-out implementation with per-destination buffers, pushers and backoff.
4. `broadcast_run_outputs` tracking, per-destination health in UI, error history.

Exit: one broadcast live to 3 destinations; killing one destination does not
affect the others.

---

## Phase 5 — Media library & Studio ✅ (2026-12-08)

Done. Verified end to end: an overlay designed in the Studio (moved lower third, mixed
Arabic/Latin text, clock, logo, ticker) went live, and its texts were changed on air from the
broadcast page without a restart; frames grabbed from the RTMP receiver show the result.
Notes and decisions:
- Uploads are chunked (2 MB pieces) because Goravel's 4 MB body limit is global and
  multipart parsing would buffer large files in memory.
- Text uses FFmpeg `drawtext` (HarfBuzz/FriBidi shaping, so Arabic works) on per-element
  transparent canvases; shapes, borders and bars are SVG rendered by librsvg in FFmpeg and
  by the browser in the Studio (same generator in Go and TS, tested for equality).
- `drawtext` has no per-character font fallback and no letter spacing: text the chosen font
  cannot draw is rejected with a clear message, and letter spacing is not offered.
  DejaVu Sans is the default because it covers both Latin and Arabic.
- Month/day names in dates are English (strftime in the C locale).
- Countdowns are computed from the moment the broadcast starts.
- Item 5 (preview) is the "Check with FFmpeg" button: the server renders the unsaved scene
  with the same filter graph a broadcast uses.


1. Media library: upload (chunked), MIME sniffing, SVG sanitize + rasterize,
   thumbnails (queued job), folders, search, rename, delete (blocked when in use).
2. Overlay scene JSON Schema (shared Go/TS), validator, compiler → filter graph,
   golden-file tests for generated filter strings.
3. Server-side rasterizer for lower thirds, shapes, frames, banners; bundled fonts.
4. Studio UI: canvas, layers panel (order, visibility, lock), properties panel,
   drag/resize/rotate, guides and safe area, timeline, undo/redo, templates.
5. Preview: rendered snapshot from FFmpeg (single frame with overlay) next to the
   canvas, to check fidelity.
6. Live text updates (ticker/lower-third text) without restarting the stream.

Exit: design an overlay in the Studio, attach it, go live; output matches preview.

---

## Phase 6 — Operations ✅ (2026-12-08)

Done, each part verified end to end:
- Monitoring: host metrics every 5 s, Servers page with history; the disk-usage alert fired
  for real on the dev machine (91% full).
- Scheduling: a one-time schedule started the broadcast on time (trigger "schedule") and
  stopped it after its duration (end reason schedule_end); DST handling covered by a test.
- Notifications: signed webhook deliveries received by a local endpoint; in-app inbox and toasts.
- Analytics and CSV export over real run history; export/import round-trip by name.
- Remote nodes: an agent enrolled with a single-use token, connected out with Ed25519
  challenge-response, ran a broadcast with an overlay (fonts and images fetched through
  signed links), and kept streaming while the control plane restarted; the run was
  re-attached afterwards without a restart, and live text edits reached the agent.
Decisions:
- The agent is `streamly agent enroll|run` from the same binary, but it starts before
  Goravel boots and uses only `internal/` packages: a node needs FFmpeg, not Postgres/Redis.
- Every FFmpeg process carries `STREAMLY_NODE`; orphan cleanup only touches its own node's
  processes (a control plane and an agent can share a machine).
- Agents receive only portable environment (TZ); each builds its own egress proxy from the
  allow-list the control plane sends.
- Runs on a server silent for more than 2 minutes are closed as node_lost.
- Placement is explicit (a broadcast runs on this server or a chosen remote server);
  automatic placement across servers is not implemented.


1. Overview dashboard (all metrics live).
2. Nodes: enrollment, `streamly:agent` command, agent protocol, heartbeats,
   `RemoteNode`, asset sync, placement.
3. Scheduling: one-time + RRULE recurring, timezone-aware, auto start/stop,
   calendar view, playlists as sources.
4. Notifications: in-app + email, Telegram bot, webhooks; rules and throttling.
5. Analytics: charts with date filters, CSV export.
6. Settings module (all categories), config export/import (secrets excluded).

---

## Phase 7 — Production readiness ✅

**Security**
- Authorization matrix test (`tests/feature/authz_matrix_test.go`). It walks
  every registered `/api/v1` route. Without a session everything except
  csrf/login returns 401 or 419. A viewer gets 403 on every mutation.
- Fuzz tests on SSRF `CheckIP`, `FilterValue`, `ValidateSVG` and `Sniff`.
  Each one checks a stated property against an independent check (an oracle),
  not just that nothing crashes. **Found and fixed:**
  - IPv6 addresses with a zone (`fd00:ec2::254%eth0`) bypassed the SSRF block list.
  - `url()` inside SVG `<style>` text was not checked, and CSS escapes could
    hide `url(`.
- `X-Forwarded-For` spoofing bypassed the rate limits. Gin trusts the header
  from anyone, so each forged address got its own bucket. Fixed with
  `api.ClientIP` and `STREAMLY_TRUSTED_PROXIES`.
- `GET /settings` returned server paths and the egress allow-list to every role;
  that block is now limited to settings.manage.
- Dependency audit: `pnpm audit` is clean. `govulncheck` found 31 issues;
  Go 1.26.11 (`toolchain` in go.mod) plus pgx, x/net, x/text, grpc and quic-go
  upgrades fixed 27. **The 4 that remain are in OpenTelemetry:** Goravel
  1.18.1, the latest release, pins otel/log v0.20, and the patched v0.21 is
  API-incompatible. They are reachable only when `OTEL_*_EXPORTER` is set,
  which is off by default.

**Observability**
- `/api/health/live`, `/api/health/ready`, and `/metrics` in Prometheus
  format behind a bearer token.
- Job health for every background loop. A panic inside a job is now
  recovered and counted instead of killing the loop.
- `deploy/prometheus/alerts.yml`, with one runbook per alert in `docs/runbooks.md`.

**Failure drills** (`docs/failure-drills.md`)
- SIGTERM, SIGKILL, PostgreSQL down, Redis down, FFmpeg killed.
- **Found and fixed:**
  - A graceful restart was recorded as `failed/node_lost` and didn't resume
    broadcasts whose recovery policy was off. Fixed with migration 000007 and
    the shutdown marker.
  - API requests hung for 60 s while Redis was down. They now get a 503
    within 1 ms.
  - Overlay render directories leaked after crashes.

**Load** (`docs/load-test.md`, `tools/wsload`)
- 2,000 WebSocket clients: p99 147 ms, 239 MB RSS.
- 5 concurrent encodes at speed ≥ 1.04.
- **Found and fixed:** concurrent starts exceeded `STREAMLY_MAX_CONCURRENT_RUNS`
  (5 started against a limit of 3). The limit is now checked under a row lock.

**Deployment** (`docs/deployment.md`, `deploy/`)
- Docker image on a Debian 13 base, because Alpine's FFmpeg has no librsvg.
- A hardened systemd unit for the control plane and one for the agent.
- Caddy for TLS, a Compose stack, and backup and restore scripts. Both
  scripts were tested end to end against the dev database.
- **Found and fixed:** Goravel checks `APP_KEY` inside a package `init`, so
  `streamly agent` could not start on a machine without one. Agents now ship
  as a separate `streamly-agent` binary that doesn't link Goravel.

**API and frontend**
- OpenAPI covers all 84 operations. It is generated from `routes/web.go`, and
  a feature test fails on drift.
- Every route except the overview is lazy-loaded. The initial JS went from
  714 kB to 615 kB, and charts (405 kB) and forms (133 kB) load on demand.

**Decided instead of building**
- *FFmpeg shim for restart-safe streams.* An agent on the same machine gives
  zero-gap control-plane upgrades with code that already exists and has been
  tested. A local control-plane restart costs about 5 s, measured. Documented
  in `docs/deployment.md#zero-gap-restarts`.

**Not done (open)**
- Disk-full drill. The disk alert exists; how a run behaves when its log
  write fails is untested.
- `hidepid=2`, nftables egress rules and systemd slice CPU limits. The
  egress proxy already enforces SSRF rules in-process; these would be defence
  in depth.
- OpenTelemetry traces. Goravel's provider is configured but off, and is
  blocked by the otel/log pin above.
- Stream keys still appear in FFmpeg's argv, visible to local users through
  `ps`. Running the service under its own user limits the exposure;
  `hidepid=2` would close it.

---

## Decisions needed before Phase 2

1. **Frontend architecture** — SPA + REST + WS (recommended) vs. `goravel/inertia`.
2. **Remove unused scaffold parts** — gRPC and the OpenAI/AI provider (not needed for Streamly)?
3. **Go module name** — rename `goravel` → `streamly`?
4. **Version control** — this folder is not a git repository yet; initialize it before Phase 2?
