import { useQueryClient } from '@tanstack/react-query'
import { Server as ServerIcon } from 'lucide-react'
import { toast } from 'sonner'
import { ConfirmDialog } from '@/components/ConfirmDialog'
import { Button } from '@/components/ui/button'
import { useCan } from '@/features/auth/api'
import { api } from '@/lib/api'
import { useState } from 'react'
import { EmptyState } from '@/components/EmptyState'
import { Page, PageHeader } from '@/components/PageHeader'
import { Skeleton } from '@/components/ui/skeleton'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'
import { formatBitrate, formatBytes, timeAgo } from '@/lib/format'
import { cn } from '@/lib/utils'
import { MetricChart } from './MetricChart'
import { useServerMetrics, useServers, type Server } from './api'
import { AddServerDialog } from './AddServerDialog'

const STATUS: Record<Server['status'], { dot: string; label: string }> = {
  online: { dot: 'bg-status-live', label: 'Online' },
  degraded: { dot: 'bg-status-warn', label: 'Degraded' },
  offline: { dot: 'bg-status-fail', label: 'Offline' },
  pending: { dot: 'bg-status-scheduled', label: 'Waiting to connect' },
  disabled: { dot: 'bg-status-idle', label: 'Disabled' },
}

export function ServersPage() {
  const { data, isPending } = useServers()
  return (
    <>
      <PageHeader title="Servers" description="Machines that run broadcasts. This server runs them locally; remote servers connect with the Streamly agent." actions={<AddServerDialog />} />
      <Page>
        {isPending ? <Skeleton className="h-64 w-full" /> : !data?.length ? (
          <EmptyState icon={ServerIcon} title="No servers yet" description="The local server appears here a few seconds after Streamly starts." />
        ) : (
          <div className="space-y-6">{data.map((s) => <ServerCard key={s.id} server={s} />)}</div>
        )}
      </Page>
    </>
  )
}

function Meter({ label, value, detail }: { label: string; value: number; detail: string }) {
  const tone = value >= 90 ? 'bg-status-fail' : value >= 75 ? 'bg-status-warn' : 'bg-brand'
  return (
    <div>
      <div className="flex items-baseline justify-between text-xs">
        <span className="text-muted-foreground">{label}</span>
        <span className="tabular">{Number.isFinite(value) ? `${value.toFixed(0)}%` : '—'}</span>
      </div>
      <div className="mt-1 h-1.5 overflow-hidden rounded-full bg-surface-sunken" role="meter" aria-valuenow={Math.round(value)} aria-valuemin={0} aria-valuemax={100} aria-label={label}>
        <div className={cn('h-full rounded-full transition-[width]', tone)} style={{ width: `${Math.min(100, value)}%` }} />
      </div>
      <p className="tabular mt-1 text-2xs text-subtle-foreground">{detail}</p>
    </div>
  )
}

function ServerCard({ server: s }: { server: Server }) {
  const [minutes, setMinutes] = useState(60)
  const history = useServerMetrics(s.id, minutes)
  const m = s.metrics
  const ramTotal = m?.ram_total_bytes || s.ram_total_bytes
  const st = STATUS[s.status]
  const hw = Object.entries(s.capabilities?.hardware_tried ?? {})
  return (
    <section className="rounded-lg border border-border bg-surface" aria-label={s.name}>
      <div className="flex flex-wrap items-center gap-x-6 gap-y-2 border-b border-border px-5 py-3">
        <div className="min-w-0 flex-1">
          <h2 className="flex items-center gap-2 text-lg font-medium">{s.name}<span className="text-xs font-normal text-muted-foreground">{s.kind === 'local' ? 'This server' : 'Remote'}</span></h2>
          <p className="truncate text-xs text-muted-foreground">{s.hostname}, {s.os}/{s.arch}, {s.cpu_cores} cores{s.cpu_model ? `, ${s.cpu_model}` : ''}</p>
        </div>
        <span className="inline-flex items-center gap-1.5 text-xs"><span className={cn('size-2 rounded-full', st.dot)} />{st.label}</span>
        <span className="tabular text-xs text-muted-foreground">{s.active_runs} of {s.max_concurrent_runs} broadcasts</span>
        <span className="text-xs text-subtle-foreground">heartbeat {timeAgo(s.last_heartbeat_at)}</span>
        {s.kind === 'remote' && <RemoveServer server={s} />}
      </div>
      <div className="grid gap-6 px-5 py-4 md:grid-cols-4">
        <Meter label="CPU" value={m?.cpu_percent ?? NaN} detail={m ? `load ${m.load_1.toFixed(2)}` : ''} />
        <Meter label="Memory" value={m && ramTotal ? (m.ram_used_bytes / ramTotal) * 100 : NaN} detail={m ? `${formatBytes(m.ram_used_bytes)} of ${formatBytes(ramTotal)}` : ''} />
        <Meter label="Storage" value={m && m.disk_total_bytes ? (m.disk_used_bytes / m.disk_total_bytes) * 100 : NaN} detail={m ? `${formatBytes(m.disk_used_bytes)} of ${formatBytes(m.disk_total_bytes)}` : ''} />
        <div>
          <p className="text-xs text-muted-foreground">Network</p>
          <p className="tabular mt-1 text-sm">↑ {formatBitrate((m?.net_tx_bps ?? 0) / 1000)}</p>
          <p className="tabular text-sm">↓ {formatBitrate((m?.net_rx_bps ?? 0) / 1000)}</p>
        </div>
      </div>
      {m?.gpus?.map((g) => (
        <div key={g.index} className="grid gap-6 border-t border-border px-5 py-4 md:grid-cols-4">
          <Meter label={`GPU ${g.index}: ${g.name}`} value={g.util_percent} detail={`${g.temperature_c.toFixed(0)} °C`} />
          <Meter label="Video encoder (NVENC)" value={g.encoder_percent} detail="" />
          <Meter label="Video decoder (NVDEC)" value={g.decoder_percent} detail="" />
          <Meter label="GPU memory" value={g.memory_total_mb ? (g.memory_used_mb / g.memory_total_mb) * 100 : NaN} detail={`${g.memory_used_mb} of ${g.memory_total_mb} MB`} />
        </div>
      ))}
      <div className="border-t border-border px-5 py-4">
        <div className="mb-2 flex items-center justify-between">
          <p className="text-xs text-muted-foreground">History</p>
          <ToggleGroup type="single" size="sm" variant="outline" value={String(minutes)} onValueChange={(v) => v && setMinutes(Number(v))}>
            {[['60', '1 h'], ['360', '6 h'], ['1440', '24 h'], ['10080', '7 d']].map(([v, l]) => <ToggleGroupItem key={v} value={v} className="px-2.5 text-xs">{l}</ToggleGroupItem>)}
          </ToggleGroup>
        </div>
        <div className="grid gap-4 md:grid-cols-3">
          <div><p className="mb-1 text-2xs text-subtle-foreground">CPU %</p><MetricChart data={history.data ?? []} dataKey="cpu_percent" unit="%" max={100} label="CPU" /></div>
          <div><p className="mb-1 text-2xs text-subtle-foreground">Memory %</p><MetricChart data={history.data ?? []} dataKey="ram_percent" unit="%" max={100} label="Memory" /></div>
          <div><p className="mb-1 text-2xs text-subtle-foreground">Upload</p><MetricChart data={history.data ?? []} dataKey="net_tx_bps" label="Upload" format={(v) => formatBitrate(v / 1000)} /></div>
        </div>
      </div>
      <div className="flex flex-wrap gap-x-6 gap-y-1 border-t border-border px-5 py-3 text-xs text-muted-foreground">
        <span>FFmpeg {s.ffmpeg_version || '—'}</span>
        <span>Encoders: {(s.capabilities?.encoders ?? []).join(', ') || '—'}</span>
        {hw.length > 0 && <span>GPU encoders: {hw.map(([k, ok]) => `${k} ${ok ? 'works' : 'unavailable'}`).join(', ')}</span>}
      </div>
    </section>
  )
}

function RemoveServer({ server }: { server: Server }) {
  const can = useCan('servers.manage')
  const qc = useQueryClient()
  if (!can) return null
  return (
    <ConfirmDialog
      trigger={<Button variant="ghost" size="sm" className="text-status-fail">Remove</Button>}
      title={`Remove ${server.name}?`}
      description="Its agent is disconnected and can't come back without enrolling again. Broadcasts assigned to it move back to this server when you edit them."
      confirmLabel="Remove server"
      destructive
      onConfirm={() => api.delete(`servers/${server.id}`).then(() => { toast.success('Server removed'); qc.invalidateQueries({ queryKey: ['servers'] }) }).catch((e) => toast.error(e.message))}
    />
  )
}
