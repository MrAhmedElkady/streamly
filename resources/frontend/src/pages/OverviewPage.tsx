import { useQuery } from '@tanstack/react-query'
import { Check, Circle } from 'lucide-react'
import { Link } from 'react-router'
import { Page, PageHeader } from '@/components/PageHeader'
import { StatusDot } from '@/components/StatusDot'
import { useCan, useSession } from '@/features/auth/api'
import { BroadcastControls } from '@/features/broadcasts/BroadcastActions'
import { isActive, useBroadcasts } from '@/features/broadcasts/api'
import { useDestinations } from '@/features/destinations/api'
import { useSources } from '@/features/sources/api'
import { useSchedules } from '@/features/schedules/api'
import { useServers } from '@/features/servers/api'
import { useNow } from '@/hooks/use-realtime'
import { api } from '@/lib/api'
import { format } from 'date-fns'
import { formatBitrate, formatDuration, parseTime, timeAgo, timeMs } from '@/lib/format'
import { cn } from '@/lib/utils'
import { useLive } from '@/stores/live'
import type { SystemInfo } from '@/types/api'

const EVENT_WORDS: Record<string, string> = { live: 'went live', recovered: 'recovered', starting: 'is starting', stopping: 'is stopping', stopped: 'stopped', failed: 'failed', reconnecting: 'is reconnecting' }

interface Capabilities { version: string; encoders: string[]; rtmps: boolean; active_runs: number; max_runs: number }

export function OverviewPage() {
  const { data: session } = useSession()
  const broadcasts = useBroadcasts()
  const sources = useSources()
  const destinations = useDestinations()
  const info = useQuery({ queryKey: ['system', 'info'], queryFn: () => api.get<SystemInfo>('system/info') })
  const canServers = useCan('servers.view')
  const caps = useQuery({ queryKey: ['system', 'capabilities'], queryFn: () => api.get<Capabilities>('system/capabilities'), retry: false, enabled: canServers })
  const live = useLive((s) => s.progress)
  const servers = useServers()
  const schedules = useSchedules()
  const recent = useQuery({ queryKey: ['events', 'recent'], queryFn: () => api.get<{ id: number; broadcast_id: string; broadcast_name: string; type: string; data: Record<string, unknown>; created_at: string }[]>('events/recent'), refetchInterval: 15_000 })
  const local = servers.data?.find((s) => s.kind === 'local')
  const upcoming = (schedules.data ?? []).filter((s) => s.next_run_at && s.enabled).sort((a, b) => a.next_run_at!.localeCompare(b.next_run_at!)).slice(0, 5)
  const bname = (id: string) => broadcasts.data?.find((b) => b.id === id)?.name ?? 'Broadcast'
  const now = useNow()

  const list = broadcasts.data ?? []
  const active = list.filter((b) => isActive(b.status) || b.status === 'failed')
  const liveCount = list.filter((b) => b.status === 'live').length
  const failed = list.filter((b) => b.status === 'failed').length
  const totalBitrate = list.filter((b) => b.status === 'live').reduce((sum, b) => sum + (live[b.id]?.bitrate_kbps ?? 0), 0)
  const firstName = session?.user.name.split(' ')[0]

  const steps = [
    { label: 'Add a source', done: (sources.data?.length ?? 0) > 0, to: '/sources' },
    { label: 'Add a destination', done: (destinations.data?.length ?? 0) > 0, to: '/destinations' },
    { label: 'Create a broadcast', done: list.length > 0, to: '/broadcasts' },
    { label: 'Go live', done: liveCount > 0 || list.some((b) => b.status === 'stopped'), to: '/broadcasts' },
  ]
  const setupDone = steps.every((s) => s.done)

  return (
    <>
      <PageHeader
        title={firstName ? `Good to see you, ${firstName}` : 'Overview'}
        description={liveCount > 0 ? `${liveCount} ${liveCount === 1 ? 'broadcast is' : 'broadcasts are'} on air.` : 'Nothing is on air right now.'}
      />
      <Page>
        <dl className="mb-6 grid grid-cols-2 overflow-hidden rounded-lg border border-border bg-surface md:grid-cols-4">
          {[
            { label: 'On air', value: liveCount.toString(), tone: liveCount > 0 ? 'text-status-live' : '' },
            { label: 'Failed', value: failed.toString(), tone: failed > 0 ? 'text-status-fail' : '' },
            { label: 'Outgoing bitrate', value: formatBitrate(totalBitrate), tone: '' },
            session && !session.account?.all_accounts ? {
              label: session.account.plan ? `${session.account.plan.name} plan` : 'Your plan',
              value: `${liveCount}/${session.account.plan?.max_live_broadcasts || '∞'}`,
              tone: session.account.expired ? 'text-status-fail' : '',
            } : { label: 'CPU / memory', value: local?.metrics ? `${local.metrics.cpu_percent.toFixed(0)}% / ${((local.metrics.ram_used_bytes / (local.metrics.ram_total_bytes || local.ram_total_bytes)) * 100).toFixed(0)}%` : '—', tone: local?.metrics && local.metrics.cpu_percent > 90 ? 'text-status-warn' : '' },
          ].map((t) => (
            <div key={t.label} className="border-r border-b border-border px-5 py-4 md:border-b-0 [&:nth-child(2n)]:border-r-0 md:[&:nth-child(2n)]:border-r md:last:border-r-0">
              <dt className="text-xs text-muted-foreground">{t.label}</dt>
              <dd className={cn('display tabular mt-1 whitespace-nowrap text-2xl font-medium sm:text-3xl', t.tone)}>{t.value}</dd>
            </div>
          ))}
        </dl>

        <div className="grid gap-6 lg:grid-cols-[minmax(0,1fr)_20rem]">
          <section aria-labelledby="active" className="rounded-lg border border-border bg-surface">
            <div className="flex items-center justify-between border-b border-border px-5 py-3">
              <h2 id="active" className="text-base font-medium">Active broadcasts</h2>
              <Link to="/broadcasts" className="text-xs text-muted-foreground hover:text-foreground">All broadcasts</Link>
            </div>
            {active.length === 0 ? (
              <p className="px-5 py-8 text-muted-foreground">
                {list.length === 0 ? 'Create a broadcast to see it here while it runs.' : 'Start a broadcast and it shows up here with its live bitrate.'}
              </p>
            ) : (
              <ul>
                {active.map((b) => {
                  const p = live[b.id]
                  const liveAt = timeMs(b.current_run?.live_at)
                  return (
                    <li key={b.id} className="flex flex-wrap items-center gap-x-6 gap-y-2 border-b border-border px-5 py-3 last:border-b-0">
                      <div className="min-w-0 flex-1">
                        <Link to={`/broadcasts/${b.id}`} className="block truncate font-medium hover:text-brand">{b.name}</Link>
                        <StatusDot status={b.status} />
                      </div>
                      <div className="tabular text-right text-[0.8125rem]">
                        <p>{b.status === 'live' && p ? formatBitrate(p.bitrate_kbps) : '—'}</p>
                        <p className="text-xs text-muted-foreground">{b.status === 'live' && liveAt ? formatDuration(now - liveAt) : ''}</p>
                      </div>
                      <BroadcastControls broadcast={b} size="sm" compact />
                    </li>
                  )
                })}
              </ul>
            )}
          </section>

          <div className="space-y-6">
            {!setupDone && (
              <section aria-labelledby="setup" className="rounded-lg border border-border bg-surface">
                <h2 id="setup" className="border-b border-border px-5 py-3 text-base font-medium">Set up your control room</h2>
                <ol>
                  {steps.map((step) => (
                    <li key={step.label} className="flex items-center gap-3 border-b border-border px-5 py-2.5 last:border-b-0">
                      <span className={cn('grid size-5 shrink-0 place-items-center rounded-full border',
                        step.done ? 'border-status-live bg-status-live/15 text-status-live' : 'border-border-strong text-subtle-foreground')}>
                        {step.done ? <Check className="size-3" /> : <Circle className="size-1.5 fill-current" />}
                      </span>
                      {step.done ? <span className="text-muted-foreground">{step.label}</span> : <Link to={step.to} className="font-medium hover:text-brand">{step.label}</Link>}
                    </li>
                  ))}
                </ol>
              </section>
            )}
            <section aria-labelledby="upcoming" className="rounded-lg border border-border bg-surface">
              <h2 id="upcoming" className="border-b border-border px-5 py-3 text-base font-medium">Coming up</h2>
              {!upcoming.length ? <p className="px-5 py-4 text-sm text-muted-foreground">Nothing scheduled. <Link to="/schedules" className="underline">Add a schedule</Link></p> : (
                <ul>{upcoming.map((s) => (
                  <li key={s.id} className="flex items-center justify-between gap-3 border-b border-border px-5 py-2.5 text-[0.8125rem] last:border-b-0">
                    <span className="truncate">{bname(s.broadcast_id)}</span>
                    <span className="tabular shrink-0 text-muted-foreground">{format(parseTime(s.next_run_at!), 'EEE HH:mm')}</span>
                  </li>))}
                </ul>
              )}
            </section>
            <section aria-labelledby="recent" className="rounded-lg border border-border bg-surface">
              <h2 id="recent" className="border-b border-border px-5 py-3 text-base font-medium">Recent events</h2>
              {!recent.data?.length ? <p className="px-5 py-4 text-sm text-muted-foreground">No events yet.</p> : (
                <ul className="max-h-72 overflow-y-auto">{recent.data.slice(0, 12).map((e) => (
                  <li key={e.id} className="border-b border-border px-5 py-2 text-[0.8125rem] last:border-b-0">
                    <Link to={`/broadcasts/${e.broadcast_id}`} className="font-medium hover:text-brand">{e.broadcast_name}</Link>{' '}
                    <span className={cn(e.type === 'failed' ? 'text-status-fail' : e.type === 'reconnecting' ? 'text-status-warn' : 'text-muted-foreground')}>{EVENT_WORDS[e.type] ?? e.type}</span>
                    <span className="block text-2xs text-subtle-foreground">{timeAgo(e.created_at)}</span>
                  </li>))}
                </ul>
              )}
            </section>
            {canServers && <section aria-labelledby="system" className="rounded-lg border border-border bg-surface">
              <h2 id="system" className="border-b border-border px-5 py-3 text-base font-medium">This server</h2>
              <dl className="grid grid-cols-[auto_1fr] gap-x-6 gap-y-2.5 px-5 py-4 text-[0.8125rem]">
                <dt className="text-muted-foreground">FFmpeg</dt>
                <dd className="truncate">{caps.data?.version ?? (caps.isError ? 'Not available' : '…')}</dd>
                <dt className="text-muted-foreground">Encoders</dt>
                <dd>{caps.data?.encoders.filter((e) => !['aac', 'libopus', 'libfdk_aac'].includes(e)).join(', ') ?? '…'}</dd>
                <dt className="text-muted-foreground">RTMPS</dt>
                <dd>{caps.data ? (caps.data.rtmps ? 'Supported' : 'Not supported') : '…'}</dd>
                <dt className="text-muted-foreground">Environment</dt>
                <dd className="capitalize">{info.data?.env ?? '…'}</dd>
              </dl>
            </section>}
          </div>
        </div>
      </Page>
    </>
  )
}
