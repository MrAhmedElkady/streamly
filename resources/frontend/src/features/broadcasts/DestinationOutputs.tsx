import { Link } from 'react-router'
import { platformLabel } from '@/features/destinations/api'
import { formatBytes } from '@/lib/format'
import { cn } from '@/lib/utils'
import type { Broadcast, OutputStatus } from '@/types/api'

const STATUS: Record<OutputStatus, { dot: string; label: string; pulse?: boolean }> = {
  connecting: { dot: 'bg-status-warn', label: 'Connecting', pulse: true },
  live: { dot: 'bg-status-live', label: 'Live', pulse: true },
  reconnecting: { dot: 'bg-status-warn', label: 'Reconnecting', pulse: true },
  failed: { dot: 'bg-status-fail', label: 'Failed' },
  stopped: { dot: 'bg-status-idle', label: 'Stopped' },
}

/** Each destination's own state in the current run (fan-out reconnects them independently). */
export function DestinationOutputs({ broadcast: b }: { broadcast: Broadcast }) {
  const outputs = new Map((b.current_run?.outputs ?? []).map((o) => [o.destination_id, o]))
  return (
    <section aria-labelledby="dest-title" className="rounded-lg border border-border bg-surface">
      <div className="flex items-center justify-between border-b border-border px-4 py-2.5">
        <h2 id="dest-title" className="text-base font-medium">Destinations</h2>
        <span className="text-xs text-muted-foreground">
          {b.output_strategy === 'tee' ? 'Shared connection' : 'Independent connections'}
        </span>
      </div>
      <ul>
        {b.destinations.map((d) => {
          const o = outputs.get(d.destination_id)
          const st = o ? STATUS[o.status] : null
          return (
            <li key={d.destination_id} className="flex flex-wrap items-center gap-x-6 gap-y-1 border-b border-border px-4 py-3 last:border-b-0">
              <div className="min-w-0 flex-1">
                <Link to="/destinations" className="block truncate font-medium hover:text-brand">{d.destination.name}</Link>
                <p className="text-xs text-muted-foreground">
                  {platformLabel(d.destination.platform)}
                  {d.encoding_profile_id ? ', own output profile' : ''}
                  {!d.enabled && ', disabled'}
                </p>
              </div>
              {st ? (
                <span className="inline-flex items-center gap-1.5 text-xs">
                  <span className="relative flex size-2">
                    {st.pulse && <span className={cn('absolute inset-0 animate-ping rounded-full opacity-50 motion-reduce:hidden', st.dot)} />}
                    <span className={cn('relative size-2 rounded-full', st.dot)} />
                  </span>
                  <span>
                    {st.label}
                    {o?.status === 'reconnecting' && o.retry_in_seconds ? <span className="text-muted-foreground">{`, retry in ${o.retry_in_seconds}s`}</span> : null}
                  </span>
                </span>
              ) : (
                <span className="text-xs text-muted-foreground">Not running</span>
              )}
              <div className="tabular w-36 text-right text-xs text-muted-foreground">
                {o && o.bytes_sent > 0 && <span>{formatBytes(o.bytes_sent)} sent</span>}
                {o && o.reconnect_count > 0 && <span className="block">{o.reconnect_count} {o.reconnect_count === 1 ? 'reconnect' : 'reconnects'}</span>}
              </div>
              {o?.last_error && o.status !== 'live' && (
                <p className="w-full text-xs text-status-fail">{o.last_error}</p>
              )}
            </li>
          )
        })}
      </ul>
    </section>
  )
}
