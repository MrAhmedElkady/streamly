import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useTopic } from '@/hooks/use-realtime'
import { useCan } from '@/features/auth/api'
import { api } from '@/lib/api'

export interface HostMetrics {
  cpu_percent: number
  ram_used_bytes: number
  ram_total_bytes?: number
  disk_used_bytes: number
  disk_total_bytes: number
  net_rx_bps: number
  net_tx_bps: number
  load_1: number
  at: string
  /** NVIDIA cards, from nvidia-smi. */
  gpus?: { index: number; name: string; util_percent: number; encoder_percent: number; decoder_percent: number; memory_used_mb: number; memory_total_mb: number; temperature_c: number }[]
}

export interface Server {
  id: string
  name: string
  /** What the owner noted it is for. */
  description: string
  /** Broadcasts assigned to it (none chosen = the local server). */
  broadcasts: { id: string; name: string; description: string; status: string }[]
  kind: 'local' | 'remote'
  hostname: string
  ip_address: string | null
  os: string
  arch: string
  go_version: string
  ffmpeg_version: string
  cpu_model: string
  cpu_cores: number
  ram_total_bytes: number
  status: 'pending' | 'online' | 'degraded' | 'offline' | 'disabled'
  max_concurrent_runs: number
  last_heartbeat_at: string | null
  capabilities: { encoders?: string[]; hardware_tried?: Record<string, boolean> }
  active_runs: number
  metrics?: HostMetrics
  /** Release the agent runs (the panel's own for the local server). */
  agent_version: string
  /** The panel's release when the agent runs another one. */
  update_to: string | null
}

export interface MetricPoint { at: string; cpu_percent: number; ram_percent: number; net_rx_bps: number; net_tx_bps: number; active_runs: number }

/** Servers with metrics kept live from the overview topic. */
export function useServers() {
  const qc = useQueryClient()
  useTopic<{ server_id: string; metrics?: HostMetrics; active_runs?: number; status?: Server['status'] }>('overview', (e) => {
    if (e.type === 'server.metrics') {
      qc.setQueryData<Server[]>(['servers'], (list) => list?.map((s) => s.id === e.data.server_id
        ? { ...s, status: 'online', metrics: { ...e.data.metrics!, ram_total_bytes: e.data.metrics!.ram_total_bytes }, active_runs: e.data.active_runs ?? s.active_runs, last_heartbeat_at: e.data.metrics!.at }
        : s))
    }
    if (e.type === 'server.status') {
      qc.setQueryData<Server[]>(['servers'], (list) => list?.map((s) => (s.id === e.data.server_id ? { ...s, status: e.data.status! } : s)))
    }
  })
  // Customers can't see servers: don't ask (it would only answer 403).
  const canView = useCan('servers.view')
  return useQuery({ queryKey: ['servers'], queryFn: () => api.get<Server[]>('servers'), retry: false, enabled: canView })
}

export function useServerMetrics(id: string, minutes: number) {
  return useQuery({
    queryKey: ['servers', id, 'metrics', minutes],
    queryFn: () => api.get<MetricPoint[]>(`servers/${id}/metrics?minutes=${minutes}`),
    refetchInterval: 30_000,
  })
}
