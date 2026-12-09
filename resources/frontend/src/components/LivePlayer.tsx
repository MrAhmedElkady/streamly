import type Hls from 'hls.js'
import { Loader2, RotateCw, VideoOff } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { api } from '@/lib/api'

type State = { kind: 'loading' } | { kind: 'playing' } | { kind: 'error'; message: string }

/**
 * Plays a server-made preview (…/preview/index.m3u8: a light 360p HLS stream
 * the server starts on demand and stops when nobody watches) with controls.
 */
export function LivePlayer({ src, label }: { src: string; label: string }) {
  const video = useRef<HTMLVideoElement>(null)
  const [state, setState] = useState<State>({ kind: 'loading' })
  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    const el = video.current
    if (!el) return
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
          manifestLoadPolicy: { default: { maxTimeToFirstByteMs: 35_000, maxLoadTimeMs: 40_000,
            timeoutRetry: { maxNumRetry: 1, retryDelayMs: 0, maxRetryDelayMs: 0 },
            errorRetry: { maxNumRetry: 1, retryDelayMs: 1000, maxRetryDelayMs: 1000 } } },
          liveSyncDurationCount: 3,
          liveMaxLatencyDurationCount: 8,
          maxBufferLength: 6,
          backBufferLength: 0,
          enableWorker: true,
        })
        hls.on(HlsLib.Events.ERROR, (_e, data) => {
          if (!data.fatal || cancelled) return
          if (data.type === HlsLib.ErrorTypes.MEDIA_ERROR) {
            hls?.recoverMediaError()
            return
          }
          let message = 'The stream could not start.'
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
        el.src = src
      } else {
        setState({ kind: 'error', message: 'This browser cannot play the stream.' })
        return
      }
      el.play().catch(() => {
        // Autoplay with sound may be blocked: start muted, the user can unmute.
        el.muted = true
        el.play().catch(() => {})
      })
    })()

    return () => {
      cancelled = true
      el.removeEventListener('playing', onPlaying)
      hls?.destroy()
      el.removeAttribute('src')
      el.load()
    }
  }, [src, attempt])

  return (
    <div className="relative aspect-video overflow-hidden rounded-md bg-black">
      <video ref={video} controls playsInline autoPlay className="size-full object-contain" aria-label={label} />
      {state.kind !== 'playing' && (
        <div className="absolute inset-0 grid place-items-center bg-black/70 p-6 text-center text-sm text-white/85">
          {state.kind === 'loading' ? (
            <div className="flex flex-col items-center gap-2"><Loader2 className="size-7 animate-spin" aria-hidden /> Connecting…</div>
          ) : (
            <div className="flex max-w-md flex-col items-center gap-3">
              <VideoOff className="size-7" aria-hidden />
              <p>{state.message}</p>
              <Button size="sm" variant="secondary" onClick={() => setAttempt((a) => a + 1)}><RotateCw /> Try again</Button>
            </div>
          )}
        </div>
      )}
    </div>
  )
}

/** A dialog that plays a preview while open. */
export function PlayerDialog({ title, src, onClose, children }: { title: string; src: string | null; onClose: () => void; children?: React.ReactNode }) {
  const close = () => {
    // Stop the server's preview now: an IPTV account's only connection is
    // free again at once (…/preview/index.m3u8 → DELETE …/preview).
    if (src) api.delete(src.replace(/^\/api\/v1\//, '').replace(/\/index\.m3u8$/, '')).catch(() => {})
    onClose()
  }
  return (
    <Dialog open={!!src} onOpenChange={(o) => { if (!o) close() }}>
      <DialogContent className="bg-popover sm:max-w-3xl">
        <DialogHeader>
          <DialogTitle className="truncate pr-6">{title}</DialogTitle>
          <DialogDescription>A light 360p preview made by the server. It stops when you close this window.</DialogDescription>
        </DialogHeader>
        {src && <LivePlayer src={src} label={`Preview of ${title}`} />}
        {children}
      </DialogContent>
    </Dialog>
  )
}
