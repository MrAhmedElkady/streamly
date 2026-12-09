import type Hls from 'hls.js'
import { Loader2, RotateCw, VideoOff } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { Button } from '@/components/ui/button'

type State = { kind: 'loading' } | { kind: 'playing' } | { kind: 'error'; message: string } | { kind: 'frames'; message: string }

/**
 * Live, smooth preview of a source behind the Studio canvas. The server turns
 * the source into a small 360p HLS stream (GET /sources/{id}/preview/index.m3u8,
 * started on demand, stopped when idle); hls.js plays it.
 */
export function SourcePreview({ sourceId }: { sourceId: string }) {
  const video = useRef<HTMLVideoElement>(null)
  const [state, setState] = useState<State>({ kind: 'loading' })
  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    const el = video.current
    if (!el) return
    const src = `/api/v1/sources/${sourceId}/preview/index.m3u8`
    let hls: Hls | null = null
    let cancelled = false
    setState({ kind: 'loading' })

    const onPlaying = () => !cancelled && setState({ kind: 'playing' })
    el.addEventListener('playing', onPlaying)

    ;(async () => {
      const { default: HlsLib } = await import('hls.js')
      if (cancelled) return
      if (HlsLib.isSupported()) {
        hls = new HlsLib({
          // The server answers the playlist once the first segments exist
          // (it may take a few seconds to connect to the source).
          manifestLoadPolicy: { default: { maxTimeToFirstByteMs: 35_000, maxLoadTimeMs: 40_000,
            timeoutRetry: { maxNumRetry: 1, retryDelayMs: 0, maxRetryDelayMs: 0 },
            errorRetry: { maxNumRetry: 1, retryDelayMs: 1000, maxRetryDelayMs: 1000 } } },
          liveSyncDurationCount: 3,
          liveMaxLatencyDurationCount: 8,
          maxBufferLength: 6,
          backBufferLength: 0,
          enableWorker: true,
        })
        hls.on(HlsLib.Events.ERROR, async (_e, data) => {
          if (!data.fatal || cancelled) return
          if (data.type === HlsLib.ErrorTypes.MEDIA_ERROR) {
            hls?.recoverMediaError()
            return
          }
          hls?.destroy()
          // hls.js does not keep the error body: ask again for the reason.
          let message = 'The preview could not start.'
          try {
            const res = await fetch(src, { credentials: 'same-origin' })
            if (!res.ok) message = (await res.json()).error?.message ?? message
          } catch { /* keep the generic message */ }
          if (cancelled) return
          // A broadcast using this source (an IPTV account's only
          // connection) writes a frame a second: show that instead.
          const frame = await fetch(`/api/v1/sources/${sourceId}/frame`, { credentials: 'same-origin', method: 'GET' }).catch(() => null)
          if (cancelled) return
          if (frame?.ok) {
            setState({ kind: 'frames', message })
            return
          }
          setState({ kind: 'error', message })
        })
        hls.loadSource(src)
        hls.attachMedia(el)
      } else if (el.canPlayType('application/vnd.apple.mpegurl')) {
        el.src = src // Safari plays HLS natively
      } else {
        setState({ kind: 'error', message: 'This browser cannot play the live preview.' })
        return
      }
      el.play().catch(() => { /* autoplay of a muted video is allowed; ignore */ })
    })()

    return () => {
      cancelled = true
      el.removeEventListener('playing', onPlaying)
      hls?.destroy()
      el.removeAttribute('src')
      el.load()
    }
  }, [sourceId, attempt])

  return (
    <div className="pointer-events-none absolute inset-0 bg-black">
      <video ref={video} muted playsInline autoPlay className="size-full object-contain" aria-label="Live preview of the background source" />
      {state.kind === 'frames' && <BroadcastFrames sourceId={sourceId} />}
      {state.kind !== 'playing' && state.kind !== 'frames' && (
        <div className="pointer-events-auto absolute inset-0 grid place-items-center bg-black/60 text-center text-white/80">
          {state.kind === 'loading' ? (
            <div className="flex flex-col items-center gap-3 text-[28px]">
              <Loader2 className="size-12 animate-spin" aria-hidden />
              Connecting to the source…
            </div>
          ) : (
            <div className="flex max-w-[70%] flex-col items-center gap-4 text-[26px]">
              <VideoOff className="size-12" aria-hidden />
              <p>{state.message}</p>
              <Button size="lg" variant="secondary" className="h-14 px-8 text-[24px]" onClick={() => setAttempt((a) => a + 1)}>
                <RotateCw className="size-6" /> Try again
              </Button>
            </div>
          )}
        </div>
      )}
    </div>
  )
}

/** The source as seen by the broadcast using it: one frame a second. */
function BroadcastFrames({ sourceId }: { sourceId: string }) {
  const [url, setUrl] = useState<string | null>(null)
  useEffect(() => {
    let alive = true
    let last: string | null = null
    const load = async () => {
      try {
        const res = await fetch(`/api/v1/sources/${sourceId}/frame`, { credentials: 'same-origin', cache: 'no-store' })
        if (!res.ok || !alive) return
        const next = URL.createObjectURL(await res.blob())
        if (!alive) return URL.revokeObjectURL(next)
        setUrl(next) // swap only once loaded: no blank flash between frames
        if (last) URL.revokeObjectURL(last)
        last = next
      } catch { /* keep the last frame */ }
    }
    load()
    const id = window.setInterval(load, 1000)
    return () => {
      alive = false
      window.clearInterval(id)
      if (last) URL.revokeObjectURL(last)
    }
  }, [sourceId])
  return (
    <div className="absolute inset-0">
      {url && <img src={url} alt="" className="size-full object-contain" />}
      <span className="absolute top-4 left-4 rounded-md bg-black/70 px-4 py-2 text-[22px] text-white/90">
        From the running broadcast · 1 frame a second (the source allows one connection)
      </span>
    </div>
  )
}
