import { ChevronLeft, Copy, Pencil, Radio } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router'
import { toast } from 'sonner'
import { EmptyState } from '@/components/EmptyState'
import { Page } from '@/components/PageHeader'
import { StatusDot } from '@/components/StatusDot'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { useCan } from '@/features/auth/api'
import { useNow } from '@/hooks/use-realtime'
import { ApiError } from '@/lib/api'
import { formatBitrate, formatBytes, formatDuration, timeAgo, timeMs, parseTime } from '@/lib/format'
import { cn } from '@/lib/utils'
import { useLive } from '@/stores/live'
import type { Broadcast, BroadcastEvent, BroadcastRun } from '@/types/api'
import { isActive, useBroadcast, useBroadcastAction, useBroadcastEvents, useBroadcastRuns, useBroadcastStats } from './api'
import { BroadcastControls } from './BroadcastActions'
import { BroadcastDialog } from './BroadcastDialog'
import { BitrateChart, type BitratePoint } from './BitrateChart'
import { DestinationOutputs } from './DestinationOutputs'
import { useServers } from '@/features/servers/api'
import { LiveTextPanel } from './LiveTextPanel'
import { LogTerminal } from './LogTerminal'

const LIVE_WINDOW = 600 // points kept from the socket (~10 minutes at 1/s)

export function BroadcastDetailPage() {
  const { id = '' } = useParams()
  const [livePoints, setLivePoints] = useState<BitratePoint[]>([])
  const { data: b, isPending, error } = useBroadcast(id, (p) => {
    if (p.bitrate_kbps > 0) setLivePoints((pts) => [...pts, { t: new Date(p.at).getTime(), kbps: p.bitrate_kbps }].slice(-LIVE_WINDOW))
  })
  const [editOpen, setEditOpen] = useState(false)
  const canManage = useCan('broadcasts.manage')
  const action = useBroadcastAction()
  const navigate = useNavigate()

  if (isPending) return <Page><Skeleton className="h-10 w-72" /><Skeleton className="mt-6 h-64 w-full" /></Page>
  if (error || !b) {
    return (
      <Page>
        <EmptyState icon={Radio} title={error instanceof ApiError && error.status === 404 ? 'Broadcast not found' : "Couldn't load this broadcast"}
          description="It may have been deleted. Go back to the list to pick another one.">
          <Button asChild variant="outline" size="sm"><Link to="/broadcasts">All broadcasts</Link></Button>
        </EmptyState>
      </Page>
    )
  }

  return (
    <>
      <div className="border-b border-border px-[var(--gutter)] pt-4 pb-5">
        <Link to="/broadcasts" className="inline-flex items-center gap-1 text-xs text-muted-foreground hover:text-foreground"><ChevronLeft className="size-3.5" />Broadcasts</Link>
        <div className="mt-2 flex flex-wrap items-center justify-between gap-4">
          <div className="min-w-0">
            <div className="flex items-center gap-3">
              <h1 className="truncate text-2xl font-semibold">{b.name}</h1>
              <StatusDot status={b.status} className="text-sm" />
            </div>
            {b.description && <p className="mt-1 max-w-[65ch] text-muted-foreground">{b.description}</p>}
          </div>
          <div className="flex items-center gap-2">
            {canManage && (
              <>
                <Button variant="ghost" size="sm" disabled={isActive(b.status)} title={isActive(b.status) ? 'Stop the broadcast to edit it' : undefined} onClick={() => setEditOpen(true)}><Pencil /> Edit</Button>
                <Button variant="ghost" size="sm" onClick={() => action.mutate({ id: b.id, action: 'duplicate' }, {
                  onSuccess: (r) => { toast.success('Broadcast duplicated'); if (r?.id) navigate(`/broadcasts/${r.id}`) },
                  onError: (e) => toast.error(e.message),
                })}><Copy /> Duplicate</Button>
              </>
            )}
            <BroadcastControls broadcast={b} />
          </div>
        </div>
      </div>

      <Page>
        <div className="grid gap-6 xl:grid-cols-[minmax(0,1fr)_22rem]">
          <div className="min-w-0 space-y-6">
            <LiveMetrics broadcast={b} livePoints={livePoints} onRunChange={() => setLivePoints([])} />
            <LiveTextPanel broadcast={b} />
            <DestinationOutputs broadcast={b} />
            <div className="h-[28rem]"><LogTerminal broadcastId={b.id} /></div>
            <RunHistory broadcastId={b.id} />
          </div>
          <aside className="space-y-6">
            <ConfigSummary broadcast={b} />
            <EventTimeline broadcastId={b.id} />
          </aside>
        </div>
      </Page>
      <BroadcastDialog open={editOpen} onOpenChange={setEditOpen} broadcast={b} />
    </>
  )
}

function LiveMetrics({ broadcast: b, livePoints, onRunChange }: { broadcast: Broadcast; livePoints: BitratePoint[]; onRunChange: () => void }) {
  const now = useNow()
  const live = useLive((s) => s.progress[b.id])
  const runId = b.current_run?.id
  const stats = useBroadcastStats(b.id, runId)
  useEffect(() => { onRunChange() }, [runId]) // eslint-disable-line react-hooks/exhaustive-deps

  const progress = live && live.runId === runId ? live : b.current_run?.live?.progress
  const on = b.status === 'live' && !!progress
  const liveAt = timeMs(b.current_run?.live_at)

  const points = useMemo(() => {
    const history = (stats.data ?? []).map((s) => ({ t: parseTime(s.bucket).getTime(), kbps: s.bitrate_kbps }))
    const firstLive = livePoints[0]?.t ?? Infinity
    return [...history.filter((p) => p.t < firstLive), ...livePoints]
  }, [stats.data, livePoints])

  const tiles = [
    { label: 'Bitrate', value: on ? formatBitrate(progress.bitrate_kbps) : '—' },
    { label: 'Frame rate', value: on ? `${(progress.fps ?? 0).toFixed(1)} fps` : '—' },
    { label: 'Speed', value: on ? `${(progress.speed ?? 0).toFixed(2)}×` : '—', warn: on && progress.speed > 0 && progress.speed < 0.95 },
    { label: 'On air', value: b.status === 'live' && liveAt ? formatDuration(now - liveAt) : '—' },
    { label: 'Dropped frames', value: on ? (progress.drop_frames ?? 0).toLocaleString() : '—', warn: on && (progress.drop_frames ?? 0) > 0 },
    { label: 'Sent', value: on && progress.total_size ? formatBytes(progress.total_size) : '—' },
  ]

  return (
    <section aria-labelledby="metrics-title" className="rounded-lg border border-border bg-surface">
      <div className="flex items-center justify-between border-b border-border px-4 py-2.5">
        <h2 id="metrics-title" className="text-base font-medium">Output</h2>
        {b.current_run && <span className="text-xs text-muted-foreground">Run attempt {b.current_run.attempt}{b.current_run.live?.pid ? `, PID ${b.current_run.live.pid}` : ''}</span>}
      </div>
      <dl className="grid grid-cols-2 border-b border-border sm:grid-cols-3 lg:grid-cols-6">
        {tiles.map((t) => (
          <div key={t.label} className="border-r border-b border-border px-4 py-3 [&:nth-child(2n)]:border-r-0 sm:[&:nth-child(2n)]:border-r sm:[&:nth-child(3n)]:border-r-0 lg:border-b-0 lg:[&:nth-child(3n)]:border-r lg:last:border-r-0">
            <dt className="text-xs text-muted-foreground">{t.label}</dt>
            <dd className={cn('display tabular mt-0.5 text-xl font-medium', t.warn && 'text-status-warn')}>{t.value}</dd>
          </div>
        ))}
      </dl>
      <div className="px-2 pt-3 pb-2">
        <p className="px-2 pb-1 text-xs text-muted-foreground">Outgoing bitrate</p>
        <BitrateChart points={points} />
      </div>
    </section>
  )
}

function ConfigSummary({ broadcast: b }: { broadcast: Broadcast }) {
  const primary = b.sources.find((s) => s.role === 'primary')
  const fallbacks = b.sources.filter((s) => s.role === 'fallback')
  const v = primary?.source.probe?.video
  return (
    <section aria-labelledby="config-title" className="rounded-lg border border-border bg-surface">
      <h2 id="config-title" className="border-b border-border px-4 py-2.5 text-base font-medium">Configuration</h2>
      <dl className="space-y-4 px-4 py-4 text-[0.8125rem]">
        <div>
          <dt className="text-xs text-muted-foreground">Source</dt>
          <dd className="font-medium">{primary?.source.name ?? '—'}</dd>
          <dd className="truncate text-xs text-muted-foreground">{primary?.source.url || primary?.source.file_path}</dd>
          {v && <dd className="tabular text-xs text-muted-foreground">{v.width}×{v.height}, {v.fps} fps, {v.codec}</dd>}
          {fallbacks.length > 0 && <dd className="mt-1 text-xs text-muted-foreground">Fallbacks: {fallbacks.map((f) => f.source.name).join(', ')}</dd>}
        </div>
        <ServerLine id={b.server_id} />
        <div>
          <dt className="text-xs text-muted-foreground">Output profile</dt>
          <dd>{b.encoding_profile?.name}</dd>
        </div>
        <div>
          <dt className="text-xs text-muted-foreground">Recovery</dt>
          <dd>{b.recovery_policy.enabled ? `Up to ${b.recovery_policy.max_attempts || 'unlimited'} restarts${b.recovery_policy.use_fallback_source && fallbacks.length ? ', with fallbacks' : ''}` : 'Off'}</dd>
        </div>
      </dl>
    </section>
  )
}

const EVENT_TEXT: Record<string, string> = {
  starting: 'Starting', live: 'Went live', recovered: 'Recovered', reconnecting: 'Lost the stream, retrying',
  stopping: 'Stopping', stopped: 'Stopped', failed: 'Failed',
}

function EventTimeline({ broadcastId }: { broadcastId: string }) {
  const { data } = useBroadcastEvents(broadcastId)
  useNow(15_000)
  return (
    <section aria-labelledby="events-title" className="rounded-lg border border-border bg-surface">
      <h2 id="events-title" className="border-b border-border px-4 py-2.5 text-base font-medium">Events</h2>
      <ol className="max-h-[32rem] overflow-y-auto px-4 py-2">
        {(data ?? []).length === 0 && <li className="py-3 text-sm text-muted-foreground">Nothing has happened yet.</li>}
        {(data ?? []).map((e) => <EventItem key={e.id} e={e} />)}
      </ol>
    </section>
  )
}

function EventItem({ e }: { e: BroadcastEvent }) {
  const tone = e.type === 'failed' ? 'bg-status-fail' : e.type === 'reconnecting' ? 'bg-status-warn' : e.type === 'live' || e.type === 'recovered' ? 'bg-status-live' : 'bg-status-idle'
  const err = typeof e.data.error === 'string' ? e.data.error : null
  const retry = typeof e.data.retry_in_seconds === 'number' ? e.data.retry_in_seconds : null
  const trigger = typeof e.data.trigger === 'string' && e.data.trigger !== 'manual' ? e.data.trigger : null
  return (
    <li className="relative border-l border-border py-2 pl-4">
      <span className={cn('absolute top-3.5 -left-[4.5px] size-2 rounded-full ring-2 ring-surface', tone)} />
      <p className="text-[0.8125rem]">
        {EVENT_TEXT[e.type] ?? e.type}
        {trigger && <span className="text-muted-foreground"> ({trigger})</span>}
        {retry !== null && <span className="text-muted-foreground"> in {retry}s</span>}
      </p>
      {err && <p className="mt-0.5 line-clamp-2 text-xs text-status-fail">{err}</p>}
      <time className="text-xs text-subtle-foreground" dateTime={e.created_at}>{timeAgo(e.created_at)}</time>
    </li>
  )
}

const END_REASON: Record<string, string> = {
  user_stop: 'Stopped', source_eof: 'Source ended', error: 'Error', schedule_end: 'Schedule ended', node_lost: 'Process lost', superseded: 'Replaced', shutdown: 'Streamly restarted',
}

function RunHistory({ broadcastId }: { broadcastId: string }) {
  const { data } = useBroadcastRuns(broadcastId)
  if (!data?.length) return null
  return (
    <section aria-labelledby="runs-title" className="overflow-x-auto rounded-lg border border-border bg-surface">
      <h2 id="runs-title" className="border-b border-border px-4 py-2.5 text-base font-medium">Run history</h2>
      <table className="w-full min-w-[40rem] text-[0.8125rem]">
        <thead>
          <tr className="border-b border-border text-left text-xs text-muted-foreground">
            <th className="px-4 py-2 font-medium">Started</th>
            <th className="px-4 py-2 font-medium">Trigger</th>
            <th className="px-4 py-2 text-right font-medium">Duration</th>
            <th className="px-4 py-2 font-medium">Result</th>
            <th className="px-4 py-2" />
          </tr>
        </thead>
        <tbody>
          {data.map((r) => <RunRow key={r.id} r={r} broadcastId={broadcastId} />)}
        </tbody>
      </table>
    </section>
  )
}

function RunRow({ r, broadcastId }: { r: BroadcastRun; broadcastId: string }) {
  const now = useNow(5000)
  const start = timeMs(r.started_at) ?? now
  const end = timeMs(r.ended_at) ?? now
  return (
    <tr className="h-[var(--row-h)] border-b border-border last:border-b-0">
      <td className="px-4">{timeAgo(r.started_at)}</td>
      <td className="px-4 text-muted-foreground">{r.trigger.charAt(0).toUpperCase() + r.trigger.slice(1)}{r.attempt > 1 ? `, attempt ${r.attempt}` : ''}</td>
      <td className="tabular px-4 text-right">{formatDuration(end - start)}</td>
      <td className="max-w-72 px-4">
        {r.ended_at ? (
          <span className={cn(r.end_reason === 'error' || r.end_reason === 'node_lost' ? 'text-status-fail' : 'text-muted-foreground')} title={r.error ?? undefined}>
            {END_REASON[r.end_reason ?? ''] ?? r.status}{r.error ? `: ${r.error}` : ''}
          </span>
        ) : <span className="text-status-live capitalize">{r.status}</span>}
      </td>
      <td className="px-4 text-right">
        <a className="text-xs text-muted-foreground hover:text-foreground" href={`/api/v1/broadcasts/${broadcastId}/logs/download?run=${r.id}`}>Log</a>
      </td>
    </tr>
  )
}

function ServerLine({ id }: { id: string | null }) {
  const { data } = useServers()
  const srv = id ? data?.find((s) => s.id === id) : data?.find((s) => s.kind === 'local')
  return (
    <div>
      <dt className="text-xs text-muted-foreground">Runs on</dt>
      <dd>{id ? (srv ? `${srv.name}${srv.status !== 'online' ? ` (${srv.status})` : ''}` : 'Removed server') : 'This server'}</dd>
    </div>
  )
}
