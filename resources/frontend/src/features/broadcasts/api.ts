import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTopic } from '@/hooks/use-realtime'
import { api } from '@/lib/api'
import { useLive } from '@/stores/live'
import type {
  Broadcast, BroadcastEvent, BroadcastRun, BroadcastStatus, LogLine, Progress, RecoveryPolicy, RunOutput, StatPoint,
} from '@/types/api'

export const broadcastsKey = ['broadcasts'] as const
const ACTIVE: BroadcastStatus[] = ['starting', 'live', 'reconnecting', 'stopping']
export const isActive = (s: BroadcastStatus) => ACTIVE.includes(s)

interface StatusEvent { broadcast_id: string; status: BroadcastStatus; run?: { id: string; status: string; attempt: number } }
interface ProgressEvent { run_id: string; broadcast_id?: string; progress?: Progress; bitrate_kbps?: number; fps?: number; speed?: number }

/** List of broadcasts kept current from the "overview" topic. */
export function useBroadcasts() {
  const qc = useQueryClient()
  const setProgress = useLive((s) => s.setProgress)
  useTopic<StatusEvent | ProgressEvent>('overview', (e) => {
    if (e.type === 'broadcast.status') {
      const d = e.data as StatusEvent
      const known = qc.getQueryData<Broadcast[]>(broadcastsKey)?.some((b) => b.id === d.broadcast_id)
      if (!known) {
        qc.invalidateQueries({ queryKey: broadcastsKey })
        return
      }
      qc.setQueryData<Broadcast[]>(broadcastsKey, (list) => list?.map((b) => (b.id === d.broadcast_id ? { ...b, status: d.status } : b)))
      if (d.status === 'live' || d.status === 'stopped' || d.status === 'failed') qc.invalidateQueries({ queryKey: broadcastsKey })
    }
    if (e.type === 'run.progress') {
      const d = e.data as ProgressEvent
      if (d.broadcast_id) {
        setProgress(d.broadcast_id, d.run_id, { bitrate_kbps: d.bitrate_kbps ?? 0, fps: d.fps ?? 0, speed: d.speed ?? 0 })
      }
    }
  })
  return useQuery({ queryKey: broadcastsKey, queryFn: () => api.get<Broadcast[]>('broadcasts') })
}

/** One broadcast, kept current from its own topic. */
export function useBroadcast(id: string, onProgress?: (p: Progress) => void) {
  const qc = useQueryClient()
  const setProgress = useLive((s) => s.setProgress)
  useTopic<StatusEvent | ProgressEvent | BroadcastEvent>(`broadcast:${id}`, (e) => {
    if (e.type === 'broadcast.status') {
      const d = e.data as StatusEvent
      qc.setQueryData<Broadcast>(['broadcasts', id], (b) => (b ? { ...b, status: d.status } : b))
      qc.invalidateQueries({ queryKey: ['broadcasts', id] })
      qc.invalidateQueries({ queryKey: ['broadcasts', id, 'runs'] })
    } else if (e.type === 'run.progress') {
      const d = e.data as ProgressEvent
      if (d.progress) {
        setProgress(id, d.run_id, d.progress)
        onProgress?.(d.progress)
      }
    } else if (e.type === 'run.output') {
      const d = e.data as unknown as { run_id: string; output: { destination_id: string; status: RunOutput['status']; bytes_sent: number; reconnects: number; error?: string; retry_in_seconds?: number } }
      qc.setQueryData<Broadcast>(['broadcasts', id], (b) => {
        if (!b?.current_run || b.current_run.id !== d.run_id) return b
        const o = d.output
        const outputs = b.current_run.outputs.map((x) =>
          x.destination_id === o.destination_id
            ? { ...x, status: o.status, bytes_sent: Math.max(x.bytes_sent, o.bytes_sent), reconnect_count: o.reconnects,
                last_error: o.error ?? (o.status === 'live' ? x.last_error : x.last_error), retry_in_seconds: o.retry_in_seconds }
            : x)
        return { ...b, current_run: { ...b.current_run, outputs } }
      })
    } else if (e.type === 'broadcast.event') {
      const ev = e.data as BroadcastEvent
      qc.setQueryData<BroadcastEvent[]>(['broadcasts', id, 'events'], (list) =>
        list && !list.some((x) => x.id === ev.id) ? [ev, ...list].slice(0, 100) : list)
    }
  })
  return useQuery({ queryKey: ['broadcasts', id], queryFn: () => api.get<Broadcast>(`broadcasts/${id}`) })
}

export function useBroadcastEvents(id: string) {
  return useQuery({ queryKey: ['broadcasts', id, 'events'], queryFn: () => api.get<BroadcastEvent[]>(`broadcasts/${id}/events`) })
}

export function useBroadcastRuns(id: string) {
  return useQuery({ queryKey: ['broadcasts', id, 'runs'], queryFn: () => api.get<BroadcastRun[]>(`broadcasts/${id}/runs`) })
}

export function useBroadcastStats(id: string, runId: string | undefined) {
  return useQuery({
    queryKey: ['broadcasts', id, 'stats', runId],
    queryFn: () => api.get<StatPoint[]>(`broadcasts/${id}/statistics${runId ? `?run=${runId}` : ''}`),
    enabled: !!runId,
  })
}

const MAX_LOG_LINES = 5000

/** Live log lines: initial fetch, then appended from the logs topic. */
export function useBroadcastLogs(id: string, paused: boolean) {
  const qc = useQueryClient()
  const key = ['broadcasts', id, 'logs']
  useTopic<{ run_id: string; lines: LogLine[] }>(paused ? null : `broadcast:${id}:logs`, (e) => {
    qc.setQueryData<{ runId?: string; lines: LogLine[] }>(key, (cur) => {
      const same = !cur?.runId || cur.runId === e.data.run_id
      const base = same ? (cur?.lines ?? []) : []
      const lines = [...base, ...e.data.lines]
      return { runId: e.data.run_id, lines: lines.length > MAX_LOG_LINES ? lines.slice(-MAX_LOG_LINES) : lines }
    })
  })
  return useQuery({
    queryKey: key,
    queryFn: async () => {
      const res = await fetch(`/api/v1/broadcasts/${id}/logs`, { credentials: 'same-origin' })
      const body = await res.json()
      return { runId: body.meta?.run_id as string | undefined, source: body.meta?.source as string, lines: (body.data ?? []) as LogLine[] }
    },
    staleTime: Infinity,
  })
}

export interface BroadcastPayload {
  name: string
  description: string
  encoding_profile_id: string
  primary_source_id: string
  fallback_source_ids: string[]
  destination_ids: string[]
  destination_profiles: Record<string, string>
  output_strategy: 'auto' | 'tee' | 'fanout'
  overlay_template_id: string | null
  server_id: string | null
  recovery_policy: RecoveryPolicy
}

export function useSaveBroadcast(id?: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (p: BroadcastPayload) => (id ? api.put<Broadcast>(`broadcasts/${id}`, p) : api.post<Broadcast>('broadcasts', p)),
    onSuccess: (b) => {
      qc.invalidateQueries({ queryKey: broadcastsKey })
      qc.setQueryData(['broadcasts', b.id], b)
    },
  })
}

type Action = 'start' | 'stop' | 'restart' | 'duplicate'

export function useBroadcastAction() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, action }: { id: string; action: Action }) => api.post<{ status?: string; id?: string }>(`broadcasts/${id}/${action}`),
    onSuccess: (_, { id }) => {
      qc.invalidateQueries({ queryKey: broadcastsKey })
      qc.invalidateQueries({ queryKey: ['broadcasts', id] })
    },
  })
}

export function useDeleteBroadcast() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api.delete(`broadcasts/${id}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: broadcastsKey }),
  })
}

export interface LiveText { key: string; label: string; text: string }

export function useLiveTexts(id: string, enabled: boolean) {
  return useQuery({ queryKey: ['broadcasts', id, 'overlay-text'], queryFn: () => api.get<LiveText[]>(`broadcasts/${id}/overlay-text`), enabled })
}

export function useSetLiveText(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: { key: string; text: string }) => api.put(`broadcasts/${id}/overlay-text`, body),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['broadcasts', id, 'overlay-text'] }),
  })
}
