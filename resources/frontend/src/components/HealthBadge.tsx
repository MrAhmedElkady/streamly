import { cn } from '@/lib/utils'
import type { HealthStatus } from '@/types/api'

const STYLE: Record<HealthStatus, { dot: string; label: string }> = {
  unknown: { dot: 'bg-status-idle', label: 'Not checked' },
  healthy: { dot: 'bg-status-live', label: 'Reachable' },
  degraded: { dot: 'bg-status-warn', label: 'Degraded' },
  unreachable: { dot: 'bg-status-fail', label: 'Unreachable' },
}

export function HealthBadge({ status, checking }: { status: HealthStatus; checking?: boolean }) {
  const s = STYLE[status]
  return (
    <span className="inline-flex items-center gap-1.5 text-xs whitespace-nowrap">
      <span className={cn('size-2 rounded-full', checking ? 'animate-pulse bg-status-scheduled' : s.dot)} />
      {checking ? 'Checking…' : s.label}
    </span>
  )
}
