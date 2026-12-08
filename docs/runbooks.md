# Streamly runbooks

One section per alert in `deploy/prometheus/alerts.yml`, plus a few common
procedures. Each section has the same order: what it means, how to confirm, what
to do.

Useful everywhere:

```bash
# Service state and recent logs (systemd install)
systemctl status streamly
journalctl -u streamly --since "15 min ago"

# Readiness with the failing check named
curl -s http://127.0.0.1:3000/api/health/ready

# FFmpeg processes Streamly started on this machine
ps -eo pid,etimes,args | grep '[S]TREAMLY_RUN_ID' || ps -eo pid,etimes,args | grep '[f]fmpeg'
```

Per-run FFmpeg logs live in `STREAMLY_RUN_LOG_DIR` (default
`storage/logs/runs/`) and can also be downloaded from the broadcast page.

## StreamlyDown

**Means:** Prometheus cannot scrape the instance. Either the process is gone,
or `/metrics` is refusing the token.

**Confirm:** `curl -s -o /dev/null -w '%{http_code}' -H "Authorization: Bearer $TOKEN" http://HOST:3000/metrics`.
A 401 means the token is wrong. A 404 means `STREAMLY_METRICS_TOKEN` is not set.
A failed connection means the process is down.

**Do:** `systemctl restart streamly`. Broadcasts that were live start again by
themselves on boot (see *Restarting* below). If the process crashed, its FFmpeg
processes are found on boot by their run marker, stopped, and their broadcasts
restarted. If it will not start, `journalctl -u streamly -n 100` names the cause,
which is usually the database or a bad `.env` value.

## StreamlyNotReady

**Means:** the instance answers but should not get traffic. The `checks`
object in `/api/health/ready` says which part is failing:

| check | value | action |
|---|---|---|
| `database` | `down` | see StreamlyDependencyDown |
| `cache` | `down` | see StreamlyDependencyDown |
| `ffmpeg` | `missing` | `STREAMLY_FFMPEG_PATH` points to nothing. Install FFmpeg or fix the path, then restart |
| `shutdown` | `draining` | expected during a restart. If it persists, the process is stuck stopping runs: wait `STREAMLY_STOP_GRACE_SECONDS` + 20 s, then `systemctl kill -s KILL streamly` |

## StreamlyDependencyDown

**Means:** the database file cannot be used (`database`), or the in-process
cache failed (`cache`). The database is a local SQLite file, so this is almost
always the disk or the file itself: the disk is full, the file or
`/var/lib/streamly` has the wrong owner or permissions, the filesystem became
read-only, or `DB_KEY` was changed (the file then reads as garbage).

**Effect while it lasts:** running FFmpeg processes keep streaming, because
they don't depend on the database. The API answers 503 (sessions live in the
database too), nothing new starts, and progress and status can't be saved.
When the database is usable again, the next reconcile (within 30 s) brings it
back in line with what is actually running.

**Do:**
- `df -h /var/lib/streamly`: free space if it is full (old media, run logs in
  `storage/logs/runs`, old backups in `backups/`).
- `ls -l /var/lib/streamly`: the `streamly.db*` files must belong to `streamly`.
- `journalctl -u streamly -n 100`: `file is not a database` means the key does not
  match the file. Restore `DB_KEY` from your backup; never generate a new one
  for an existing database.
- `dmesg | tail`: I/O errors or a read-only remount point at the disk.

Streamly recovers by itself once the file is usable; no restart is needed.
Check afterwards with `/api/health/ready`.

## StreamlyJobStalled

**Means:** a background loop has not finished an iteration for 2 minutes. The
loops are `reconcile` (adopt and clean up processes), `heartbeat` (server
metrics), `schedules` (scheduled starts and stops) and `offline_check`.

**Confirm:** compare `streamly_job_last_duration_seconds{job="…"}` with
`streamly_job_runs_total`. If runs are not increasing, the loop is blocked.
SQLite allows one writer at a time; a writer waits up to 10 s
(`busy_timeout`) and then fails with `database is locked`, so look for that
in `journalctl -u streamly`. A slow disk (check `iostat -x 1`) is the usual
cause.

**Do:** if the disk is the problem, fix it first. Otherwise restart Streamly (live broadcasts restart with a
short gap; see *Restarting*). A missed `schedules` tick is caught up within 10
minutes. Starts later than that are skipped and recorded on the schedule.

## StreamlyJobPanics

**Means:** a job iteration panicked. Streamly recovered and the loop goes on,
but whatever that iteration was doing did not happen.

**Do:** `journalctl -u streamly | grep -A30 "background job panicked"` gives the
job name and the stack trace. File it as a bug, with the trace. If it repeats
every iteration, the job's work is not getting done: for `schedules`, start
the affected broadcasts by hand until a fix ships.

## StreamlyEncoderSlow

**Means:** FFmpeg encodes slower than real time (`speed < 0.95`). Destinations
will buffer or drop the stream.

**Confirm:** on the server, `top` for CPU. The broadcast page shows FPS and
speed live.

**Do, in order of impact:**
1. Lower the encoding profile, for example 1080p to 720p, or pick a faster preset.
2. Move the broadcast to a less loaded server (Broadcast → Server).
3. Overlays with many text layers cost CPU. Simplify the scene.
4. If the source is a file or playlist on slow storage, check disk I/O with `iostat -x 2`.

## StreamlyDestinationFlapping

**Means:** one destination keeps dropping and reconnecting. The other
destinations of the same broadcast are not affected: every destination has its
own pusher.

**Confirm:** the broadcast page shows the destination's last error. The run's log
(download from the broadcast page) has the exact FFmpeg message.

**Common causes:** a stream key that was regenerated on the platform (the error
mentions authentication or "Input/output error" right after connecting), the
platform limiting the bitrate, or packet loss on the uplink. Use **Destinations →
Test** to check the key and reachability without going live.

## StreamlyServerOffline

**Means:** a streaming server stopped sending heartbeats.

- *The local server:* the control plane itself is in trouble. See StreamlyDown.
- *A remote agent:* on that machine, check `systemctl status streamly-agent` and
  `journalctl -u streamly-agent`. The agent reconnects by itself, and its runs
  keep streaming while it is disconnected. It re-attaches them when it comes
  back.

## Procedures

### Restarting

`systemctl restart streamly` stops every run on the local server cleanly
(SIGINT, then SIGKILL after `STREAMLY_STOP_GRACE_SECONDS`) and records the stop
as a shutdown. On boot it restarts the broadcasts that were live. Viewers see a
gap of a few seconds; most platforms keep the same live session if the gap is
short.

To restart without any gap, run broadcasts on a **remote agent** (a second
`streamly-agent` on the same machine works). Agent runs belong to the agent
process, so they keep streaming while the control plane restarts, and the agent
re-attaches them when it reconnects. See `docs/deployment.md#zero-gap-restarts`.

### Stop everything now

`systemctl stop streamly` stops all local runs cleanly before the process exits.
Runs on remote agents keep going: stop them from the UI, or stop the agent
service on that machine.

### Rotate the app key

`APP_KEY` encrypts stream keys and other secrets. Changing it makes every
stored stream key unreadable. Before rotating, export the settings
(Settings → Import & export). Afterwards, re-enter each destination's stream key.

### Restore from backup

See `docs/deployment.md#backup-and-restore`.
