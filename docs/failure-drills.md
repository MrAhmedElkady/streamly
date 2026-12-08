# Failure drills

Run on 2026-12-08 against a single-node install. The setup was a 720p30 HLS
source pushed to a local RTMP receiver, with Postgres 17 and Redis 8 in Docker.
Times run from the moment the fault was injected until a new run reported
`live`.

| # | Fault | Stream | Back live | Recorded as | Notifications |
|---|---|---|---|---|---|
| 1 | baseline start | — | 1 s | `live` | — |
| 2 | `SIGTERM` to Streamly, then start it again | stopped cleanly, restarted on boot | **5.2 s** | `stopped / shutdown`, new run `recovery` | none |
| 3 | `SIGKILL` to Streamly, start it 2 s later | FFmpeg kept streaming as an orphan until boot, which killed and restarted it | **8.3 s** | `failed / node_lost`, new run `recovery` | reconnecting, recovered |
| 4 | PostgreSQL stopped for 30 s | **uninterrupted**: same FFmpeg process, no receiver reconnects | — | unchanged | none |
| 5 | Redis stopped for 30 s | **uninterrupted** | — | unchanged | none |
| 6 | `kill -9` of the FFmpeg process | restarted according to the recovery policy | **3.1 s** | `failed / error` ("FFmpeg was terminated"), new run attempt 2 | reconnecting, recovered |
| 7 | destination receiver down (Phase 3) | other destinations unaffected; the failed one retries with backoff | per policy | output `failed` / `reconnecting` | per destination |

## Behaviour during dependency outages

**PostgreSQL down.** Readiness 503, liveness 200, and
`streamly_dependency_up{dependency="database"} 0`. Running streams continue.
API calls fail. Progress and statistics writes are dropped and logged (`schedule
tick`, `reconcile: list runs`); the loops keep running. Recovered 2 s after
PostgreSQL returned, without a restart.

**Redis down.** Readiness 503. The API answers **503 within 1 ms**
(`code: unavailable`), because a background probe detects the outage within
2 s. Realtime publishes fail and are logged; the dashboard then misses live
progress until Redis returns. Sessions survive a Redis restart (RDB
persistence).

## Defects found and fixed by these drills

1. **A graceful restart was recorded as a failure.** The `end_reason` check
   constraint rejected `shutdown`, so runs stopped by a restart were closed at
   boot as `failed / node_lost`. They then counted as failures in analytics,
   and a broadcast whose recovery policy was off stayed down after a plain
   restart. Fixed by migration `20261208000007`. Shutdown now marks its runs
   before stopping them, and boot resumes them as attempt 1 whatever the
   policy is.
2. **API requests hung for 60 s while Redis was down.** The rate limiter and
   the session store waited on Redis until the request deadline. Fixed by the
   Redis probe and the `RequireDependencies` middleware, which sits ahead of
   both.

## Re-running

The receiver discards media: `ffmpeg -listen 1 -i rtmp://127.0.0.1:19350/live/testkey -c copy -f null -`
(restart it in a loop). Watch the runs with:

```sql
SELECT status, end_reason, trigger, attempt, started_at FROM broadcast_runs ORDER BY started_at DESC LIMIT 3;
```
