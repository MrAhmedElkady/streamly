import { cn } from '@/lib/utils'

export type BroadcastStatus =
  | 'draft' | 'scheduled' | 'starting' | 'live' | 'reconnecting' | 'stopping' | 'stopped' | 'failed'

const STYLE: Record<BroadcastStatus, { dot: string; label: string; pulse?: boolean }> = {
  draft: { dot: 'bg-status-idle', label: 'Draft' },
  scheduled: { dot: 'bg-status-scheduled', label: 'Scheduled' },
  starting: { dot: 'bg-status-warn', label: 'Starting', pulse: true },
  live: { dot: 'bg-status-live', label: 'Live', pulse: true },
  reconnecting: { dot: 'bg-status-warn', label: 'Reconnecting', pulse: true },
  stopping: { dot: 'bg-status-idle', label: 'Stopping' },
  stopped: { dot: 'bg-status-idle', label: 'Stopped' },
  failed: { dot: 'bg-status-fail', label: 'Failed' },
}

export function StatusDot({ status, showLabel = true, className }: { status: BroadcastStatus; showLabel?: boolean; className?: string }) {
  const s = STYLE[status]
  return (
    <span className={cn('inline-flex items-center gap-1.5 text-xs', className)}>
      <span className="relative flex size-2">
        {s.pulse && <span className={cn('absolute inset-0 animate-ping rounded-full opacity-50 motion-reduce:hidden', s.dot)} />}
        <span className={cn('relative size-2 rounded-full', s.dot)} />
      </span>
      {showLabel ? s.label : <span className="sr-only">{s.label}</span>}
    </span>
  )
}
