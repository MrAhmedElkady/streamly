import type Hls from 'hls.js'
import { Loader2, RotateCw, VideoOff } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { Button } from '@/components/ui/button'

type State = { kind: 'loading' } | { kind: 'playing' } | { kind: 'error'; message: string }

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
          let message = 'The preview could not start.'
          const body = data.response && 'data' in data.response ? data.response.data : undefined
          if (typeof body === 'string') {
            try {
              message = JSON.parse(body).error?.message ?? message
            } catch { /* not JSON */ }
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
      {state.kind !== 'playing' && (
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
