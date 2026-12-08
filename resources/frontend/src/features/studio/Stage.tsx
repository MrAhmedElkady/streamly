import { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'
import type { MediaAsset } from '@/types/api'
import { ElementView } from './ElementView'
import { byZ, useStudio } from './store'
import type { OverlayElement } from './types'
import { uuid } from '@/lib/browser'
import { SourcePreview } from './SourcePreview'

type Handle = 'nw' | 'n' | 'ne' | 'e' | 'se' | 's' | 'sw' | 'w'
const HANDLES: Handle[] = ['nw', 'n', 'ne', 'e', 'se', 's', 'sw', 'w']
const SNAP = 6 // screen pixels

interface Guide { axis: 'x' | 'y'; pos: number }

interface DragState {
  id: string
  mode: 'move' | Handle
  startX: number
  startY: number
  orig: Pick<OverlayElement, 'x' | 'y' | 'width' | 'height'>
  moved: boolean
}

export function Stage({ assets, backgroundSourceId, startedAt }: { assets: Map<string, MediaAsset>; backgroundSourceId: string | null; startedAt: number }) {
  const scene = useStudio((s) => s.scene)!
  const selectedId = useStudio((s) => s.selectedId)
  const time = useStudio((s) => s.time)
  const showSafe = useStudio((s) => s.showSafeArea)
  const { select, checkpoint, live, updateElement } = useStudio.getState()
  const outer = useRef<HTMLDivElement>(null)
  const [zoom, setZoom] = useState(0.4)
  const [guides, setGuides] = useState<Guide[]>([])
  const drag = useRef<DragState | null>(null)
  const { width: CW, height: CH } = scene.canvas
  const ordered = useMemo(() => byZ(scene.elements), [scene.elements])
  const selected = scene.elements.find((e) => e.id === selectedId)

  useLayoutEffect(() => {
    const el = outer.current
    if (!el) return
    const fit = () => {
      const pad = 32
      setZoom(Math.max(0.05, Math.min((el.clientWidth - pad) / CW, (el.clientHeight - pad) / CH)))
    }
    fit()
    const ro = new ResizeObserver(fit)
    ro.observe(el)
    return () => ro.disconnect()
  }, [CW, CH])

  // Snap a moving box to canvas edges/center and other elements' edges/centers.
  const snap = (id: string, x: number, y: number, w: number, h: number) => {
    const th = SNAP / zoom
    const xs = [0, CW / 2, CW]
    const ys = [0, CH / 2, CH]
    for (const e of scene.elements) {
      if (e.id === id || !e.visible) continue
      xs.push(e.x, e.x + e.width / 2, e.x + e.width)
      ys.push(e.y, e.y + e.height / 2, e.y + e.height)
    }
    const found: Guide[] = []
    const best = (edges: number[], lines: number[]) => {
      let delta = Infinity
      let line = 0
      for (const edge of edges) for (const l of lines) {
        const d = l - edge
        if (Math.abs(d) < Math.abs(delta) && Math.abs(d) <= th) { delta = d; line = l }
      }
      return { delta: Number.isFinite(delta) ? delta : 0, line, hit: Number.isFinite(delta) }
    }
    const bx = best([x, x + w / 2, x + w], xs)
    const by = best([y, y + h / 2, y + h], ys)
    if (bx.hit) found.push({ axis: 'x', pos: bx.line })
    if (by.hit) found.push({ axis: 'y', pos: by.line })
    return { x: x + bx.delta, y: y + by.delta, guides: found }
  }

  const onPointerDown = (e: React.PointerEvent, el: OverlayElement, mode: DragState['mode'] = 'move') => {
    e.stopPropagation()
    select(el.id)
    if (el.locked || e.button !== 0) return
    ;(e.target as Element).setPointerCapture(e.pointerId)
    drag.current = { id: el.id, mode, startX: e.clientX, startY: e.clientY, orig: { x: el.x, y: el.y, width: el.width, height: el.height }, moved: false }
  }

  const onPointerMove = (e: React.PointerEvent) => {
    const d = drag.current
    if (!d) return
    const dx = (e.clientX - d.startX) / zoom
    const dy = (e.clientY - d.startY) / zoom
    if (!d.moved) {
      if (Math.abs(dx) * zoom < 2 && Math.abs(dy) * zoom < 2) return
      d.moved = true
      checkpoint()
    }
    let { x, y, width, height } = d.orig
    if (d.mode === 'move') {
      const s = snap(d.id, x + dx, y + dy, width, height)
      x = s.x
      y = s.y
      setGuides(s.guides)
    } else {
      const m = d.mode
      if (m.includes('e')) width = Math.max(4, d.orig.width + dx)
      if (m.includes('s')) height = Math.max(4, d.orig.height + dy)
      if (m.includes('w')) { width = Math.max(4, d.orig.width - dx); x = d.orig.x + d.orig.width - width }
      if (m.includes('n')) { height = Math.max(4, d.orig.height - dy); y = d.orig.y + d.orig.height - height }
      if (e.shiftKey && m.length === 2) {
        const ratio = d.orig.width / d.orig.height
        if (width / height > ratio) width = height * ratio
        else height = width / ratio
        if (m.includes('w')) x = d.orig.x + d.orig.width - width
        if (m.includes('n')) y = d.orig.y + d.orig.height - height
      }
    }
    live((s) => ({ ...s, elements: s.elements.map((el) => (el.id === d.id ? { ...el, x: Math.round(x), y: Math.round(y), width: Math.round(width), height: Math.round(height) } : el)) }))
  }

  const onPointerUp = () => {
    drag.current = null
    setGuides([])
  }

  // Keyboard: nudge, delete, undo/redo, duplicate, deselect.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const tag = (e.target as HTMLElement)?.tagName
      if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || (e.target as HTMLElement)?.isContentEditable) return
      const st = useStudio.getState()
      const mod = e.ctrlKey || e.metaKey
      if (mod && e.key.toLowerCase() === 'z') { e.preventDefault(); if (e.shiftKey) st.redo(); else st.undo(); return }
      if (mod && e.key.toLowerCase() === 'y') { e.preventDefault(); st.redo(); return }
      const sel = st.scene?.elements.find((x) => x.id === st.selectedId)
      if (!sel) return
      if (e.key === 'Escape') { st.select(null); return }
      if (e.key === 'Delete' || e.key === 'Backspace') {
        e.preventDefault()
        st.commit((s) => ({ ...s, elements: s.elements.filter((x) => x.id !== sel.id) }))
        st.select(null)
        return
      }
      if (mod && e.key.toLowerCase() === 'd') {
        e.preventDefault()
        const copy = { ...sel, id: uuid(), name: `${sel.name} copy`, x: sel.x + 24, y: sel.y + 24, z: Math.max(...st.scene!.elements.map((x) => x.z)) + 1 }
        st.commit((s) => ({ ...s, elements: [...s.elements, copy] }))
        st.select(copy.id)
        return
      }
      const step = e.shiftKey ? 10 : 1
      const moves: Record<string, [number, number]> = { ArrowLeft: [-step, 0], ArrowRight: [step, 0], ArrowUp: [0, -step], ArrowDown: [0, step] }
      if (moves[e.key] && !sel.locked) {
        e.preventDefault()
        updateElement(sel.id, { x: sel.x + moves[e.key][0], y: sel.y + moves[e.key][1] })
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [updateElement])

  return (
    <div ref={outer} className="relative grid min-h-0 flex-1 place-items-center overflow-hidden bg-[#0d0f11]" onPointerDown={() => select(null)}>
      <div style={{ width: CW * zoom, height: CH * zoom }} className="relative shadow-overlay">
        <div
          className="absolute top-0 left-0 origin-top-left overflow-hidden"
          style={{ width: CW, height: CH, transform: `scale(${zoom})`,
            background: backgroundSourceId ? '#000' : 'repeating-conic-gradient(#202326 0% 25%, #1a1c1f 0% 50%) 0 0 / 64px 64px' }}
          onPointerMove={onPointerMove}
          onPointerUp={onPointerUp}
          onPointerCancel={onPointerUp}
        >
          {backgroundSourceId && <SourcePreview key={backgroundSourceId} sourceId={backgroundSourceId} />}
          {ordered.filter((el) => el.visible).map((el) => (
            <div key={el.id} onPointerDown={(e) => onPointerDown(e, el)} style={{ cursor: el.locked ? 'default' : 'move' }}>
              <ElementView el={el} t={time} assets={assets} startedAt={startedAt} />
            </div>
          ))}

          {showSafe && (
            <>
              <div className="pointer-events-none absolute border border-dashed border-white/25" style={{ inset: `${CH * 0.035}px ${CW * 0.035}px` }} />
              <div className="pointer-events-none absolute border border-white/15" style={{ inset: `${CH * 0.05}px ${CW * 0.05}px` }} />
            </>
          )}

          {guides.map((g, i) => (
            <div key={i} className="pointer-events-none absolute bg-[#ff4fd8]"
              style={g.axis === 'x' ? { left: g.pos, top: 0, bottom: 0, width: 1 / zoom } : { top: g.pos, left: 0, right: 0, height: 1 / zoom }} />
          ))}

          {selected && selected.visible && (
            <div className="pointer-events-none absolute" style={{
              left: selected.x, top: selected.y, width: selected.width, height: selected.height,
              transform: selected.rotation ? `rotate(${selected.rotation}deg)` : undefined,
              outline: `${2 / zoom}px solid var(--accent-color)`,
            }}>
              {!selected.locked && HANDLES.map((h) => {
                const size = 10 / zoom
                const pos: React.CSSProperties = {
                  width: size, height: size, position: 'absolute', pointerEvents: 'auto', background: 'var(--accent-color)', borderRadius: 2 / zoom,
                  left: h.includes('w') ? -size / 2 : h.includes('e') ? `calc(100% - ${size / 2}px)` : `calc(50% - ${size / 2}px)`,
                  top: h.includes('n') ? -size / 2 : h.includes('s') ? `calc(100% - ${size / 2}px)` : `calc(50% - ${size / 2}px)`,
                  cursor: `${h}-resize`,
                }
                return <div key={h} style={pos} onPointerDown={(e) => onPointerDown(e, selected, h)} onPointerMove={onPointerMove} onPointerUp={onPointerUp} />
              })}
            </div>
          )}
        </div>
      </div>
      <div className="tabular pointer-events-none absolute bottom-2 left-3 text-2xs text-white/40">{CW}×{CH} at {Math.round(zoom * 100)}%</div>
    </div>
  )
}
