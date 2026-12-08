# Load test

Run on 2026-12-08 on the development machine: 4 cores, 15 GB RAM (about 5 GB
free), and Postgres and Redis in Docker on the same host. These numbers show
behaviour under load on modest hardware; they are not a capacity ceiling.

## Realtime (WebSocket) fan-out

`tools/wsload` opens N signed-in clients, subscribes them to topics, and
measures how long each event takes from the server's timestamp to the client.
Server and clients ran on the same host.

| Clients | Topics | Events delivered | p50 | p95 | p99 | Server RSS | Server CPU | Disconnects |
|---:|---|---:|---:|---:|---:|---:|---:|---:|
| 200 | overview + 1 broadcast | 293/s | 5 ms | 11 ms | 18 ms | — | — | 0 |
| 1,000 | overview + 1 broadcast | 1,665/s | 21 ms | 47 ms | 58 ms | 161 MB | 3 % | 0 |
| 2,000 | overview + 1 broadcast | 2,866/s | 38 ms | 94 ms | 147 ms | 239 MB | 6.5 % | 0 |
| 500 | overview, **during 5 concurrent encodes** | 1,333/s | 10 ms | 26 ms | 45 ms | — | — | 0 |

Each connection costs about 2 goroutines and 80–110 KB of memory. The live
encoder's speed stayed at 1.04 throughout, so fan-out does not compete with
broadcasting.

```bash
go run ./tools/wsload -cookiejar cookies.txt -n 1000 -topics overview,broadcast:<id> -d 60s
```

## Concurrent broadcasts

Five broadcasts ran at the same time (same 720p30 HLS source, 480p output
profile, each with its own RTMP receiver), alongside the source generator.

- All five held **speed 1.04–1.09 with 0 dropped frames** for 2 minutes. Total
  CPU use was 20–80 %. The 720p generator and the five decoders were the main
  cost.
- Killing the control plane with all five live: **all five were live again
  about 5 s after it restarted**.

## Concurrency limit under concurrent starts

Five simultaneous start requests were sent with `STREAMLY_MAX_CONCURRENT_RUNS=3`.

- **Before the fix: all 5 started.** The limit was checked against the
  in-memory engine before the start transaction, so the requests raced past
  it.
- **After the fix:** the start transaction locks the server's row and counts
  its active runs in the database. **Exactly 3 started, and 2 got "That server
  is already running its limit of 3 broadcasts."** This held in 3 out of 3
  rounds.

## Sizing guidance

The cost of a broadcast is almost entirely FFmpeg; Streamly itself used
under 7 % of one core even with 2,000 dashboard clients. Size servers by
encoding load:

- copy-only fan-out (source already in the target codec): tens of broadcasts per core;
- 720p30 x264 `veryfast`: roughly one broadcast per 1–1.5 cores;
- 1080p30 x264 `veryfast`: roughly one broadcast per 2–3 cores;
- hardware encoders (NVENC, QSV, VAAPI, once detected) move the work off the CPU.

Set `STREAMLY_MAX_CONCURRENT_RUNS` to what the server sustains at `speed ≥ 1.0`.
The `StreamlyEncoderSlow` alert fires when a run drops below that.
