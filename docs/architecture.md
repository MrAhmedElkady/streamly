# Streamly — Architecture

Status: Phase 1 proposal · 2026-12-08
Companion documents: [database-schema.md](database-schema.md) · [implementation-plan.md](implementation-plan.md)

> **Update: single-binary storage.** PostgreSQL and Redis have been removed.
> Streamly now runs as one process with no external services:
>
> | Was | Now |
> |---|---|
> | PostgreSQL | One SQLite file (`goravel/sqlite`, `ncruces/go-sqlite3`, pure Go), encrypted at rest with `DB_KEY` through the Adiantum VFS. WAL mode, foreign keys on, `busy_timeout` 10 s. See `internal/sqlitedb`. |
> | Redis sessions | `sessions` table in the same encrypted file (`app/session`), so logins survive restarts |
> | Redis cache, rate limits | In-process memory store |
> | Redis queue | `sync` (nothing is queued; background work runs in Streamly's own loops) |
> | Redis pub/sub for realtime | In-process `MemoryBroker`; one API instance per installation |
> | `FOR UPDATE` / `SKIP LOCKED` | Write transactions take SQLite's write lock at `BEGIN` (`_txlock=immediate`), so they run one at a time |
>
> Releases ship one binary per architecture plus `install.sh`, which sets up
> a systemd service (see [deployment.md](deployment.md)). The sections below
> are the original design record; where they mention PostgreSQL or Redis,
> read the table above.

---

## 1. Verified environment

Everything below was checked against the code in this repository and the Go
module cache, not assumed.

| Item | Found | Notes |
|---|---|---|
| Goravel framework | `v1.18.1` (full scaffold) | `go.mod` module name is still `goravel` — rename to `streamly` in Phase 2 |
| HTTP driver | `goravel/gin v1.18.1` | |
| DB driver | `goravel/postgres v1.18.0` | Local PostgreSQL 17.10 |
| Redis driver | `goravel/redis v1.18.0` **available, not installed** | Provides cache, session **and queue** drivers. Local Redis 8.8 |
| Go toolchain | 1.26.5 (go.mod says 1.25.0) | |
| FFmpeg / FFprobe | 6.1.5 at `/usr/bin` | Built with libx264, libx265, NVENC, QSV, VAAPI encoders |
| Node / pnpm | 24.18 / 11.17 | |

### Framework capabilities confirmed in source

| Need | Goravel v1.18.1 provides | Gap / decision |
|---|---|---|
| ORM, transactions | `Orm().Transaction(func(tx Query) error)`, `LockForUpdate()`, `SharedLock()` | No `SKIP LOCKED` → use `Raw` SQL for job claiming |
| Migrations | Schema builder with `Uuid`, `Ulid`, `Jsonb`, `Enum`, `Foreign*`, `Unique`, `Index`, `TimestampsTz`, `SoftDeletesTz` | Partial indexes need raw SQL in the migration |
| Queue | `sync`, `database`, custom drivers; Redis via `goravel/redis` | Use Redis queue |
| Scheduler | Cron + `EverySecond()…`, `SkipIfStillRunning()`, `DelayIfStillRunning()`, `OnOneServer()` (implemented with a cache lock) | `OnOneServer` needs a shared cache → Redis cache store |
| Auth | `session` guard and `jwt` guard; ORM user provider; `Gate` with `Define/Before/After` | Session guard for the browser; custom guard for API tokens |
| CSRF | `http/middleware/VerifyCsrfToken` | Used for cookie-authenticated mutations |
| Rate limiting | `RateLimiter().For(...)` + `Throttle` middleware | |
| Encryption | `Crypt().EncryptString/DecryptString` (keyed by `APP_KEY`) | Wrapped behind a `SecretBox` interface with a key-version column so rotation can be added later |
| Process | `Process().Run/Start`, `Timeout`, `Env`, `OnOutput`; `Running.Stop(timeout, sig)`, `Signal`, `PID`; Unix processes start with `Setpgid: true` | **Not enough for long-lived FFmpeg** — no `ExtraFiles`, no credentials/rlimits, no custom `SysProcAttr`. See §6 |
| WebSockets | **None** in the framework or gin driver | `ctx.Request().Origin()` (`*http.Request`) and `ctx.Response().Writer()` are exposed, so a WebSocket library can upgrade inside a Goravel route |
| Events | Synchronous/queued event bus | Not a pub/sub transport; realtime uses its own hub (§8) |
| Storage | Filesystem facade with `PutFile/PutFileAs` | Local disk first, S3-compatible later |

---

## 2. Frontend integration decision

### Option evaluated: `goravel/inertia` v1.18.0

An official-org Inertia adapter **does exist** (`github.com/goravel/inertia`,
v1.18.0 published 2026-07-22). It implements the Inertia v3 protocol on
`petaki/inertia-go`, supports Vite with HMR, SSR with CSR fallback, and an
`inertia:install --stack=react` scaffold. It requires Go 1.26+ and Goravel
v1.18+, both of which we meet.

Tradeoffs for Streamly specifically:

| | Inertia | Separate SPA + REST API |
|---|---|---|
| Boilerplate for CRUD pages | Less (no API layer, no client routing) | More |
| Realtime-heavy screens (live metrics, logs, studio) | Data still has to come over WebSocket + client state; Inertia gives little here | Natural fit with TanStack Query + WS cache updates |
| A public REST API is required anyway | Yes — remote agents, API tokens ("API settings"), config export/import, future integrations. Inertia would mean **two** server interfaces | One API serves the UI, scripts and integrations |
| TanStack Query, React Router (requested stack) | Conflicts with Inertia's routing and data model | Used as intended |
| Maturity | ~5 months old, roadmap still tracks the path to "v1.0.0"; React stack added recently | No adapter dependency |

**Decision: separate React SPA + REST API + WebSocket**, in the same repository.
Inertia is a reasonable choice for page-oriented apps, but Streamly is an
operations console whose most important screens are realtime and whose API
must exist regardless.

### Shape of the integration

- `resources/frontend/` is an independent Vite + React + TypeScript project
  (pnpm). It builds on its own (`pnpm build`) and has its own lint/test.
- **Same origin in every environment**, which removes CORS from the main path:
  - Dev: Vite on `:5173` proxies `/api` and `/ws` to Goravel on `:3000`.
  - Prod: Goravel serves the built SPA (`go:embed` of `resources/frontend/dist`)
    with an SPA fallback route; one binary ships everything.
- Browser auth: Goravel **session guard**, database session store (`sessions` table), cookie
  `HttpOnly; Secure; SameSite=Lax`. CSRF token from `GET /api/v1/auth/csrf`,
  sent in `X-CSRF-TOKEN` on mutating requests.
- CORS stays enabled only for explicitly configured origins (for API-token
  clients); cookies are never accepted cross-origin.
- Type sync: the API is described by an OpenAPI 3.1 document
  (`docs/api/openapi.yaml`), and `openapi-typescript` generates
  `src/types/api.gen.ts`. CI fails if the generated file is stale. Zod
  schemas for forms are written by hand and mirror the backend request rules.

---

## 3. System overview

```
                         ┌──────────────────────────── Control plane (Goravel) ───────────────────────────┐
 Browser (React SPA) ──► │ HTTP API (gin)  ─►  Controllers ─► Services ─► Domain (internal/*)             │
          ▲   WS         │ WS hub  ◄─── Redis pub/sub ◄─── Event publisher                                 │
          └──────────────│ Scheduler (OnOneServer)   Queue workers (Redis)   Node registry                 │
                         │ Egress proxy (SSRF guard)  LocalNode (in-process engine)                        │
                         └────────────┬───────────────────────────────┬───────────────────────────────────┘
                                      │ PostgreSQL / Redis             │ wss:// (agent connects OUT)
                                      ▼                                ▼
                                                       ┌──────── Broadcast node (same binary, agent mode) ─────┐
                                                       │ Agent client ─► Engine ─► Supervisor ─► FFmpeg procs  │
                                                       │ Local state store, asset cache, metrics collector     │
                                                       └───────────────────────────────────────────────────────┘
```

**One binary, several roles**, all inside Goravel (no extra backends):

| Role | How it runs |
|---|---|
| API + WS + scheduler + local node | `go run .` / `./streamly` |
| Queue worker | `./artisan queue:work` (can also run in-process) |
| Remote broadcast node | `./artisan streamly:agent --server=wss://… ` (same binary) |

A single-server install uses the in-process **LocalNode**; it implements the
same `Node` interface as a remote agent, so the broadcast code path is the
same in both cases.

---

## 4. Code layout

Goravel conventions for everything framework-facing; plain Go packages under
`internal/` for the domain and media engine. **`internal/*` packages never
import `goravel/app/facades`** — they receive dependencies through
constructors, which keeps them unit-testable without the framework.

```
app/
  http/controllers/api/v1/   thin controllers: bind → authorize → call service → resource
  http/requests/             Goravel form requests (validation)
  http/resources/            response transformers (secrets never leave here)
  http/middleware/           auth, csrf, permission, request-id, api-token
  models/                    ORM models
  services/                  application services: transactions, permissions, orchestration
  jobs/  listeners/  events/
  console/commands/          streamly:agent, streamly:reconcile, streamly:doctor, …
  providers/                 binds internal/* implementations into the container
internal/
  broadcast/     state machine, run lifecycle, recovery policies (pure domain)
  ffmpeg/        capability detection, probe, argument builder, progress/log parser
  overlay/       scene schema, validator, compiler → filter graph
  pipeline/      output planning (profile grouping, tee vs fan-out)
  process/       executor, supervisor, identity, reconciliation
  node/          Node interface, LocalNode, RemoteNode, agent protocol
  realtime/      topic hub, throttling/coalescing, in-process broker
  media/         asset ingest, MIME sniffing, thumbnails, content addressing
  monitoring/    host metrics (CPU/RAM/net/disk)
  security/      SSRF policy, egress proxy, SecretBox, redaction
resources/frontend/   React SPA (see §11)
docs/
```

---

## 5. Broadcast domain

### Broadcast vs. run

A **broadcast** is configuration (source(s), destinations, encoding, overlay,
recovery policy). A **run** is one execution of it on one node. Statistics,
logs and events belong to runs, so history survives edits and restarts.

### State machine

```
draft ──► scheduled ──► starting ──► live ──► stopping ──► stopped
  │            │            │         │  ▲          ▲
  │            ▼            ▼         ▼  │          │
  └────────► starting     failed ◄─ reconnecting ───┘
                             │
                    (retry policy) ─► starting
```

- Every transition goes through `broadcast.Transition(from, to)` which rejects
  illegal moves, inside a DB transaction with `SELECT … FOR UPDATE` on the
  broadcast row, and writes a `broadcast_events` row in the same transaction.
- **No duplicate processes**: a partial unique index allows at most one run per
  broadcast in an active state (`starting/live/reconnecting/stopping`). A second
  "start" fails at the database, not in a race-prone `if`.
- HTTP handlers only request transitions; they never start FFmpeg. Start/stop
  is delivered to the node asynchronously, and the UI follows over WebSocket.

### Pause

FFmpeg has no pause for a live RTMP output; stalling the stream makes
platforms drop it. "Pause" is therefore:
- **File/playlist sources**: stop with the position recorded, resume with `-ss`.
- **Live sources**: switch to a configured slate (fallback) source.
Shown as unavailable when the broadcast has neither.

### Recovery

Per broadcast: max attempts, backoff (exponential with jitter, capped), window
after which the counter resets, fallback source order, and "failed" threshold.
Source failure and destination failure are handled separately (§7).

---

## 6. FFmpeg engine and process supervision

### Why not the Goravel Process facade for streams

The facade is used for **short-lived** commands (`ffprobe`, `ffmpeg -version`,
`-encoders`, thumbnail extraction), where `Run()` + `Timeout()` fit well.
Long-running encoders need things it does not expose: extra file descriptors
(progress on fd 3, media on stdin/stdout), dropping to an unprivileged user,
resource limits, and an identity marker. So `internal/process` uses `os/exec`
directly behind an `Executor` interface (mocked in tests).

### Argument building

- Arguments are built as `[]string` and passed to `exec.Command` — **no shell,
  ever**.
- Every value that enters a filter graph goes through one escaping function per
  FFmpeg quoting level (filter option value, filter-graph level), with tests
  for `:`, `'`, `\`, `,`, `;`, `[`, `]`, `%`.
- User text for `drawtext` is written to a file and referenced with
  `textfile=`; it is never placed in the filter string. With `reload=1` this
  also lets tickers update live without restarting the stream.
- Inputs are restricted with `-protocol_whitelist` per source type.

### Progress and logs

- `-progress pipe:3 -nostats` → key/value progress blocks on fd 3, parsed into
  `{frame, fps, bitrate, total_size, out_time, speed, dup, drop}`.
- stderr goes through a classifier (error / warning / reconnect / info) and a
  redactor (stream keys, URL credentials), then into: a per-run log file
  (rotated, downloadable), a 5k-line in-memory ring buffer for live view, and
  `broadcast_logs` for warnings and errors only.

### Supervisor and process identity

A PID in the database is never trusted on its own. Each process gets:

- `STREAMLY_RUN_ID=<uuid>` in its environment,
- its own process group (so FFmpeg children die with it),
- a record of `{pid, start_time_ticks (from /proc/<pid>/stat), boot_id}`.

A process is "ours" only if all of these match on reconciliation (reading
`/proc/<pid>/environ` works because FFmpeg runs as our service user).

Stop sequence: `SIGINT` to the group (FFmpeg flushes cleanly) → wait
`stop_grace` (default 10s) → `SIGKILL` the group.

**Reconciliation** runs at startup and every 30s:
1. Scan `/proc` for processes carrying `STREAMLY_RUN_ID`.
2. Our process with no active run → kill (orphan).
3. Active run with no live process → mark failed, apply recovery policy.
4. Active run whose process is alive but whose pipes were lost (control plane
   restarted) → in Phase 3 it is killed and restarted (a few seconds of
   interruption). In Phase 7 a small **shim** (`streamly ffmpeg-shim`, same
   binary) will own FFmpeg's pipes and expose a Unix socket, so the service can
   restart or upgrade without touching live streams.

### Hardware encoding

`ffmpeg -encoders` and a 1-frame trial encode decide what is really usable
(an encoder listed in the build does not mean a GPU is present — this
machine's build lists NVENC/QSV/VAAPI). Capabilities are stored per node;
encoding profiles pick from `libx264` (default), `libx265`, `h264_nvenc`,
`h264_qsv`, `h264_vaapi`, `h264_amf` through one `VideoEncoder` interface.

---

## 7. Multiple destinations

Destinations are grouped by an **output profile hash** (codec, resolution,
fps, bitrates, GOP, audio). Each group is encoded once. Within a group there
are two strategies:

| | `tee` (single process) | `fanout` (Go-mediated, **default for 2+ destinations**) |
|---|---|---|
| How | `-f tee "[f=flv:onfail=ignore]url1\|[f=flv:onfail=ignore]url2"` | Encoder writes MPEG-TS to stdout; Go copies it to one `-c copy` pusher process per destination through bounded per-destination buffers |
| CPU | Lowest | +1 lightweight remux process per destination |
| One destination fails | Ignored, but **stays down** until the whole process restarts | Only that pusher reconnects, with its own backoff; others and the encoder continue |
| Slow destination | Can back-pressure the encoder | Its buffer overflows → that pusher is restarted; others unaffected |
| Per-destination stats | Limited | Bytes, uptime, reconnects per destination |

`tee` remains available for single-destination or resource-constrained nodes.

Implemented (Phase 4): the encoder writes to an `os.Pipe` read in 188-byte-aligned
64 KiB chunks; each destination has a bounded queue (128 chunks ≈ 8 MiB). A full queue
means the destination is too slow, and its pusher is killed and restarted rather than
slowing the encoder. A restarting pusher drops stale queued data so it rejoins near
live. Pusher backoff runs from 2 s up to 30 s and resets after a successful connection.
Different profiles become separate encoder groups that share decoded input via
`split` in one filter graph when they are on the same node.

**Telegram Live** is just a destination type with presets: RTMPS URL
(`rtmps://…rtmp.t.me/s/`), the key from the Telegram client, H.264/AAC with a
2s keyframe interval. RTMPS requires FFmpeg built with TLS; node capability
detection checks for it.

---

## 8. Realtime

- Endpoint `GET /ws`, upgraded inside a Goravel route using
  `ctx.Request().Origin()` and `ctx.Response().Writer()` with
  `github.com/coder/websocket`. Authenticated with the session cookie;
  `Origin` checked against `APP_URL`.
- Clients subscribe to topics: `overview`, `broadcast:<id>`,
  `broadcast:<id>:logs`, `node:<id>`, `notifications`. Authorization is checked
  per subscription.
- Producers publish to the in-process broker, which relays to the sockets of
  this instance. (Originally Redis pub/sub for several instances; Streamly now
  runs one instance per installation.)
- **Throttling**: progress is coalesced to at most 1 message/s per run; host
  metrics every 5s; log lines are batched every 250ms, capped per second, and
  only sent to sockets subscribed to that run's log topic. Lifecycle events are
  never dropped.
- The frontend applies WS messages to the TanStack Query cache
  (`setQueryData`), and refetches on reconnect to close any gap.

---

## 9. Multi-server (nodes and agents)

- **Registration**: an admin creates a single-use enrollment token (15 min
  TTL, stored hashed). The agent generates an Ed25519 key pair, enrolls with the
  token and its public key, and stores the private key locally (0600).
- **Connection**: the agent connects **out** to the control plane over `wss://`
  (works behind NAT; nodes expose no inbound management port). Each connection
  starts with challenge–response signed by the node key.
- **Protocol**: JSON envelopes `{id, type, ts, payload}` with acks. Commands
  (`run.start`, `run.stop`, `probe`, `asset.fetch`, `capabilities.refresh`)
  are idempotent by command id. Secrets (stream keys) travel only inside
  `run.start` over that channel and are kept only in memory on the node.
- **Heartbeat** every 5s with host metrics and run summaries; offline after
  3 missed beats. If the control plane is unreachable, **running streams keep
  running**; the node keeps its local state and resynchronizes on reconnect.
- **Assets** are fetched by the node through short-lived signed URLs and cached
  by content hash.
- Placement: explicit node per broadcast (this server or a chosen remote server).

Implemented (Phase 6): `streamly agent enroll --server URL --token T` creates an Ed25519
key and registers it; `streamly agent run` dials `/agent/v1/connect`, answers the
challenge, and sends `hello` with the runs it is still running so the control plane can
re-attach them. `run.start` carries the run spec plus a file manifest: generated overlay
files inline, fonts and media as HMAC-signed, expiring links the agent downloads into a
content-keyed cache; the agent rewrites paths (inputs, extra inputs, filter graph, concat
lists) to its local copies. Engine events from the agent (`run.live`, `run.progress`,
`run.logs`, `run.output`, `run.exited`) call the same hooks as the local engine.

---

## 10. Security

| Threat | Control |
|---|---|
| SSRF via M3U8/HTTP sources (including segment URLs inside playlists and DNS rebinding) | FFmpeg runs with `http_proxy`/`https_proxy` pointing to Streamly's built-in **egress proxy**, whose dialer rejects loopback, RFC1918, link-local, CGNAT, multicast and metadata IPs **at connect time**. Allow-list overrides per deployment. Must be verified for HTTPS (CONNECT) in the Phase 3 spike |
| SSRF via RTMP input / non-HTTP protocols | Resolve-and-check before start, `-protocol_whitelist`, and (documented for production) an nftables owner-match rule blocking private ranges for the FFmpeg user |
| Command injection | Argument arrays only, escaping functions with tests, overlay scenes validated against a schema before compilation |
| Path traversal | Assets addressed by ID; paths built from content hashes, never from user file names; every resolved path must stay under the storage root |
| Malicious uploads | Size limits, MIME sniffing on content (not extension), image re-encode for thumbnails, SVG accepted only after sanitizing (no scripts, no external refs) and rasterized before FFmpeg sees it |
| Stream key exposure | Encrypted at rest; write-only in the API (responses show `has_stream_key` and a masked suffix); redacted from logs. **Known limitation**: the key is in FFmpeg's argv, readable from `/proc` by the same user or root — production guide requires a dedicated user and `/proc` mounted with `hidepid=2` |
| Session abuse | HttpOnly cookies, CSRF, login throttling, session rotation on login. Rate limits key on `api.ClientIP`, which believes `X-Forwarded-For` only from `STREAMLY_TRUSTED_PROXIES`. Gin's default trusts it from anyone; that allowed a limit bypass, found in Phase 7 |
| Privilege | RBAC through `Gate`, checked in services as well as routes |
| Runaway resources | Per-node max concurrent runs, enforced under a row lock on the server so concurrent starts cannot exceed it; FFmpeg under rlimits. Optional cgroup (systemd slice) CPU/memory limits are not yet shipped |
| Accountability | `audit_logs` for every mutating action and auth event |

---

## 11. Frontend architecture

- Stack as requested: React, TypeScript, Vite, React Router, Tailwind,
  shadcn/ui (Radix), Lucide, TanStack Query, Zustand, React Hook Form + Zod,
  Recharts, Sonner, Framer Motion, date-fns.
- Feature-sliced: `src/features/<feature>/{api,components,hooks,schemas,pages}`;
  `src/components/ui` holds customized shadcn components; `src/lib` holds the
  API client, WS client, and formatting.
- Zustand only for client state (theme, density, sidebar, studio editor state
  with undo/redo). Server state lives only in TanStack Query.
- Design tokens as CSS variables (dark-first, graphite surfaces, muted status
  colors, configurable accent, compact/comfortable density), consumed by
  Tailwind. Full system defined in Phase 2.

### Studio (overlay editor) rendering model

The browser preview and FFmpeg output must match. To make that possible:

- The scene format (`overlay.Scene`, JSON, versioned) is the single contract,
  validated by a JSON Schema shared by Go and TypeScript.
- The browser draws the scene on a canvas over a video preview of the source.
- The compiler maps each element type to FFmpeg:
  - text, clock, date, countdown, ticker → `drawtext` (time expressions,
    `textfile=` with `reload=1`), with fonts from a bundled font set used both by
    the browser (`@font-face`) and FFmpeg (`fontfile=`);
  - image, logo, watermark → extra looped input + `overlay`, with
    `colorchannelmixer` for opacity and `rotate` for rotation;
  - lower thirds, shapes, frames, banners → rasterized server-side to PNG and
    overlaid, which guarantees the same pixels as the preview;
  - timeline → `enable='between(t,in,out)'`; fades via alpha expressions.
- Element types the compiler cannot express are rejected at validation, not
  silently dropped.

---

## 12. Known limitations and open questions

1. HTTPS-through-proxy behaviour of this FFmpeg build must be confirmed in the
   Phase 3 spike; if it fails, HLS sources are relayed by Streamly itself.
2. Exact preview/output parity for text depends on identical fonts and
   rasterization; small sub-pixel differences are expected.
3. Restarting the control plane stops local runs cleanly and resumes them on
   boot: a gap of about 5 s, measured. Runs on an agent (which can be on the same
   machine) are not interrupted. This replaced the planned FFmpeg shim; see
   `docs/deployment.md#zero-gap-restarts`.
4. Stream keys in FFmpeg argv (see §10).
5. Statistics retention: `broadcast_statistics` is kept at 10s resolution for
   30 days, then downsampled; TimescaleDB is optional, not required.
6. Four OpenTelemetry advisories remain until Goravel moves past otel/log
   v0.20. They are reachable only when OTEL exporters are enabled.
7. The full `streamly` binary needs `APP_KEY` even for `streamly agent`,
   because Goravel checks it in a package init. Agent machines use
   `cmd/streamly-agent`.

## 13. Production operations (Phase 7)

- **Health:** `/api/health/live` (process), `/api/health/ready` (database,
  cache, FFmpeg, not draining), `/metrics` (Prometheus format, bearer token).
- **Background jobs** run through `obs.Track`. Each iteration records its
  duration and last success, and a panic is recovered and counted instead of
  stopping the loop.
- **Shutdown:** SIGTERM marks local runs `end_reason = 'shutdown'` before
  stopping them. Boot then resumes them as attempt 1 regardless of the
  recovery policy, and records them as `stopped/shutdown`, not as failures.
- **Dependency outages:** a probe runs `SELECT 1` on the database every 2 s.
  While the database file is unusable (disk full, permissions, wrong key),
  `RequireDependencies` answers 503 ahead of the session store, so requests
  fail fast. Running streams are not interrupted; the loops log, carry on, and
  recover when it is usable again.
- **Concurrency limit:** the start transaction (a SQLite write transaction,
  so starts run one at a time) counts the server's active runs.
- See `docs/runbooks.md`, `docs/failure-drills.md`, `docs/load-test.md`,
  `docs/deployment.md`.
