import { create } from 'zustand'
import type { Progress } from '@/types/api'

const EMPTY: Progress = { frame: 0, fps: 0, bitrate_kbps: 0, total_size: 0, out_time_ns: 0, speed: 0, dup_frames: 0, drop_frames: 0, end: false, at: '' }

/** Latest FFmpeg progress per broadcast, fed by the realtime socket. */
interface LiveState {
  progress: Record<string, Progress & { runId: string }>
  /** Merges into the run's latest progress; partial updates (overview topic) keep the other fields. */
  setProgress: (broadcastId: string, runId: string, p: Partial<Progress>) => void
  clear: (broadcastId: string) => void
}

export const useLive = create<LiveState>()((set) => ({
  progress: {},
  setProgress: (broadcastId, runId, p) =>
    set((s) => {
      const prev = s.progress[broadcastId]
      const base = prev && prev.runId === runId ? prev : EMPTY
      return { progress: { ...s.progress, [broadcastId]: { ...base, ...p, runId } } }
    }),
  clear: (broadcastId) =>
    set((s) => {
      const next = { ...s.progress }
      delete next[broadcastId]
      return { progress: next }
    }),
}))
