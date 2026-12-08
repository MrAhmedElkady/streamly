import { Pause, Play, SkipBack } from 'lucide-react'
import { useEffect, useMemo, useRef } from 'react'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { ELEMENT_LABELS } from './defaults'
import { byZ, useStudio } from './store'

/** Playhead and one bar per element showing when it is on screen. */
export function TimelineBar() {
  const scene = useStudio((s) => s.scene)!
  const time = useStudio((s) => s.time)
  const playing = useStudio((s) => s.playing)
  const selectedId = useStudio((s) => s.selectedId)
  const { setTime, setPlaying, select } = useStudio.getState()
  const track = useRef<HTMLDivElement>(null)

  const span = useMemo(() => {
    let max = 30_000
    for (const e of scene.elements) {
      const tl = e.timeline
      if (tl) max = Math.max(max, tl.out_ms + 5000, tl.in_ms + 10_000, tl.loop_ms * 2)
    }
    return Math.ceil(max / 10_000) * 10_000
  }, [scene.elements])

  useEffect(() => {
    if (!playing) return
    let last = performance.now()
    let raf = 0
    const tick = (now: number) => {
      const t = useStudio.getState().time + (now - last)
      last = now
      setTime(t > span ? 0 : t)
      raf = requestAnimationFrame(tick)
    }
    raf = requestAnimationFrame(tick)
    return () => cancelAnimationFrame(raf)
  }, [playing, span, setTime])

  const seek = (clientX: number) => {
    const r = track.current?.getBoundingClientRect()
    if (!r) return
    setTime(Math.max(0, Math.min(span, ((clientX - r.left) / r.width) * span)))
  }
  const pct = (ms: number) => `${(Math.min(ms, span) / span) * 100}%`
  const rows = byZ(scene.elements).reverse()

  return (
    <div className="border-t border-border bg-surface">
      <div className="flex items-center gap-2 border-b border-border px-3 py-1.5">
        <Button variant="ghost" size="icon-sm" aria-label="Back to start" onClick={() => setTime(0)}><SkipBack /></Button>
        <Button variant="ghost" size="icon-sm" aria-label={playing ? 'Pause' : 'Play'} onClick={() => setPlaying(!playing)}>{playing ? <Pause /> : <Play />}</Button>
        <span className="tabular w-16 text-xs">{(time / 1000).toFixed(1)} s</span>
        <span className="text-2xs text-subtle-foreground">Time since the broadcast starts. Elements outside their time show faded.</span>
      </div>
      <div className="max-h-40 overflow-y-auto">
        <div className="relative grid grid-cols-[10rem_1fr]">
          <span aria-hidden className="pointer-events-none absolute top-0 bottom-0 z-10 w-px bg-status-warn"
            style={{ left: `calc(10rem + (100% - 10rem) * ${Math.min(time, span) / span})` }} />
          <div />
          <div ref={track} className="relative h-6 cursor-pointer border-b border-border"
            onPointerDown={(e) => { (e.target as Element).setPointerCapture(e.pointerId); seek(e.clientX) }}
            onPointerMove={(e) => e.buttons === 1 && seek(e.clientX)}>
            {Array.from({ length: span / 5000 + 1 }).map((_, i) => (
              <span key={i} className="tabular absolute top-1 text-2xs text-subtle-foreground" style={{ left: pct(i * 5000), transform: 'translateX(-50%)' }}>{i * 5}s</span>
            ))}
          </div>
          {rows.map((el) => {
            const tl = el.timeline
            const start = tl?.in_ms ?? 0
            const end = tl?.out_ms ? tl.out_ms : span
            return [
              <button key={`${el.id}-n`} type="button" onClick={() => select(el.id)}
                className={cn('truncate border-b border-border px-3 py-1 text-left text-xs text-muted-foreground hover:text-foreground', selectedId === el.id && 'text-foreground')}>
                {el.name || ELEMENT_LABELS[el.type].label}
              </button>,
              <div key={`${el.id}-b`} className="relative h-7 border-b border-border" onClick={() => select(el.id)}>
                {tl?.loop_ms ? (
                  Array.from({ length: Math.ceil((span - start) / tl.loop_ms) }).map((_, i) => (
                    <span key={i} className="absolute top-1.5 h-4 rounded-sm bg-brand/50" style={{ left: pct(start + i * tl.loop_ms), width: pct(tl.out_ms - tl.in_ms) }} />
                  ))
                ) : (
                  <span className={cn('absolute top-1.5 h-4 rounded-sm', selectedId === el.id ? 'bg-brand' : 'bg-brand/50', !el.visible && 'opacity-30')}
                    style={{ left: pct(start), width: `calc(${pct(end)} - ${pct(start)})` }} />
                )}
              </div>,
            ]
          })}
        </div>
      </div>
    </div>
  )
}
