import { useQuery } from '@tanstack/react-query'
import { Check, Circle } from 'lucide-react'
import { Link } from 'react-router'
import { Page, PageHeader } from '@/components/PageHeader'
import { StatusDot } from '@/components/StatusDot'
import { useSession } from '@/features/auth/api'
import { BroadcastControls } from '@/features/broadcasts/BroadcastActions'
import { isActive, useBroadcasts } from '@/features/broadcasts/api'
import { useDestinations } from '@/features/destinations/api'
import { useSources } from '@/features/sources/api'
import { useNow } from '@/hooks/use-realtime'
import { api } from '@/lib/api'
import { formatBitrate, formatDuration, timeMs } from '@/lib/format'
import { cn } from '@/lib/utils'
import { useLive } from '@/stores/live'
import type { SystemInfo } from '@/types/api'

interface Capabilities { version: string; encoders: string[]; rtmps: boolean; active_runs: number; max_runs: number }

export function OverviewPage() {
  const { data: session } = useSession()
  const broadcasts = useBroadcasts()
  const sources = useSources()
  const destinations = useDestinations()
  const info = useQuery({ queryKey: ['system', 'info'], queryFn: () => api.get<SystemInfo>('system/info') })
  const caps = useQuery({ queryKey: ['system', 'capabilities'], queryFn: () => api.get<Capabilities>('system/capabilities'), retry: false })
  const live = useLive((s) => s.progress)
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
            { label: 'Server capacity', value: caps.data ? `${caps.data.active_runs} of ${caps.data.max_runs}` : '—', tone: '' },
          ].map((t) => (
            <div key={t.label} className="border-r border-b border-border px-5 py-4 md:border-b-0 [&:nth-child(2n)]:border-r-0 md:[&:nth-child(2n)]:border-r md:last:border-r-0">
              <dt className="text-xs text-muted-foreground">{t.label}</dt>
              <dd className={cn('display tabular mt-1 text-3xl font-medium', t.tone)}>{t.value}</dd>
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
            <section aria-labelledby="system" className="rounded-lg border border-border bg-surface">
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
            </section>
          </div>
        </div>
      </Page>
    </>
  )
}
