import { create } from 'zustand'
import type { LiveApply, OverlayElement, Scene } from './types'

const HISTORY_LIMIT = 100

interface StudioState {
  scene: Scene | null
  name: string
  selectedId: string | null
  past: Scene[]
  future: Scene[]
  dirty: boolean
  time: number // ms, the timeline playhead
  playing: boolean
  showSafeArea: boolean
  backgroundSourceId: string | null
  /** Result of the last save for each running broadcast (broadcast id → result). */
  liveApply: Record<string, LiveApply>

  load: (scene: Scene, name: string) => void
  setName: (name: string) => void
  select: (id: string | null) => void
  /** Apply a change and record it in history. */
  commit: (fn: (s: Scene) => Scene) => void
  /** Apply a change without a history entry (dragging, typing). Call checkpoint() first. */
  live: (fn: (s: Scene) => Scene) => void
  checkpoint: () => void
  updateElement: (id: string, patch: Partial<OverlayElement>, record?: boolean) => void
  updateProps: (id: string, patch: Record<string, unknown>, record?: boolean) => void
  undo: () => void
  redo: () => void
  markSaved: () => void
  setTime: (ms: number) => void
  setPlaying: (p: boolean) => void
  toggleSafeArea: () => void
  setBackgroundSource: (id: string | null) => void
  setLiveApply: (results: LiveApply[]) => void
}

function mapElement(s: Scene, id: string, fn: (e: OverlayElement) => OverlayElement): Scene {
  return { ...s, elements: s.elements.map((e) => (e.id === id ? fn(e) : e)) }
}

export const useStudio = create<StudioState>()((set, get) => ({
  scene: null,
  name: '',
  selectedId: null,
  past: [],
  future: [],
  dirty: false,
  time: 0,
  playing: false,
  showSafeArea: true,
  backgroundSourceId: null,
  liveApply: {},

  load: (scene, name) => set({ scene, name, selectedId: null, past: [], future: [], dirty: false, time: 0, playing: false }),
  setName: (name) => set({ name, dirty: true }),
  select: (id) => set({ selectedId: id }),
  checkpoint: () => {
    const { scene, past } = get()
    if (scene) set({ past: [...past, scene].slice(-HISTORY_LIMIT), future: [] })
  },
  commit: (fn) => {
    const { scene, past } = get()
    if (!scene) return
    set({ scene: fn(scene), past: [...past, scene].slice(-HISTORY_LIMIT), future: [], dirty: true })
  },
  live: (fn) => {
    const { scene } = get()
    if (scene) set({ scene: fn(scene), dirty: true })
  },
  updateElement: (id, patch, record = true) => {
    const fn = (s: Scene) => mapElement(s, id, (e) => ({ ...e, ...patch }))
    if (record) get().commit(fn)
    else get().live(fn)
  },
  updateProps: (id, patch, record = true) => {
    const fn = (s: Scene) => mapElement(s, id, (e) => ({ ...e, props: { ...e.props, ...patch } }))
    if (record) get().commit(fn)
    else get().live(fn)
  },
  undo: () => {
    const { past, scene, future } = get()
    if (!past.length || !scene) return
    set({ scene: past[past.length - 1], past: past.slice(0, -1), future: [scene, ...future], dirty: true })
  },
  redo: () => {
    const { past, scene, future } = get()
    if (!future.length || !scene) return
    set({ scene: future[0], future: future.slice(1), past: [...past, scene], dirty: true })
  },
  markSaved: () => set({ dirty: false }),
  setTime: (ms) => set({ time: Math.max(0, ms) }),
  setPlaying: (playing) => set({ playing }),
  toggleSafeArea: () => set((s) => ({ showSafeArea: !s.showSafeArea })),
  setBackgroundSource: (id) => set({ backgroundSourceId: id }),
  setLiveApply: (results) => set({ liveApply: Object.fromEntries(results.map((r) => [r.broadcast_id, r])) }),
}))

/** Elements sorted bottom-to-top (render order). */
export const byZ = (els: OverlayElement[]) => [...els].sort((a, b) => a.z - b.z)

/** Renumber z after reordering so values stay 0..n-1. */
export function withOrder(els: OverlayElement[]): OverlayElement[] {
  return els.map((e, i) => ({ ...e, z: i }))
}

/** Whether an element shows at time t (ms), mirroring the compiler's enable expression. */
export function visibleAt(e: OverlayElement, t: number): boolean {
  const tl = e.timeline
  if (!tl || (tl.in_ms === 0 && tl.out_ms === 0)) return true
  if (t < tl.in_ms) return false
  if (tl.loop_ms > 0) return (t - tl.in_ms) % tl.loop_ms < tl.out_ms - tl.in_ms
  return tl.out_ms === 0 || t <= tl.out_ms
}

/** Opacity multiplier from fades at time t. */
export function fadeAt(e: OverlayElement, t: number): number {
  const tl = e.timeline
  if (!tl) return 1
  let f = 1
  if (tl.fade_in_ms > 0 && t >= tl.in_ms && t < tl.in_ms + tl.fade_in_ms) f = (t - tl.in_ms) / tl.fade_in_ms
  if (tl.fade_out_ms > 0 && tl.out_ms > 0 && t > tl.out_ms - tl.fade_out_ms) f = Math.min(f, Math.max(0, (tl.out_ms - t) / tl.fade_out_ms))
  return f
}
