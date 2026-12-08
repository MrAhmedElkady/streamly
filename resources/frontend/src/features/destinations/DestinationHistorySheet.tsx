import { Link } from 'react-router'
import { HealthBadge } from '@/components/HealthBadge'
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from '@/components/ui/sheet'
import { Skeleton } from '@/components/ui/skeleton'
import { formatBytes, timeAgo } from '@/lib/format'
import { cn } from '@/lib/utils'
import type { Destination } from '@/types/api'
import { useDestinationHistory } from './api'

export function DestinationHistorySheet({ destination, onOpenChange }: { destination?: Destination; onOpenChange: (o: boolean) => void }) {
  const { data, isPending } = useDestinationHistory(destination?.id)
  return (
    <Sheet open={!!destination} onOpenChange={onOpenChange}>
      <SheetContent className="w-full gap-0 overflow-y-auto bg-popover sm:max-w-md">
        <SheetHeader className="border-b border-border">
          <SheetTitle>{destination?.name}</SheetTitle>
          <SheetDescription>Recent broadcasts sent here, newest first.</SheetDescription>
          {destination && (
            <div className="flex items-center gap-3 pt-1">
              <HealthBadge status={destination.health_status} />
              {destination.last_error_at && <span className="text-xs text-muted-foreground">last error {timeAgo(destination.last_error_at)}</span>}
            </div>
          )}
          {destination?.last_error && destination.health_status !== 'healthy' && (
            <p className="text-xs text-status-fail">{destination.last_error}</p>
          )}
        </SheetHeader>
        <ol className="px-4 py-2">
          {isPending && Array.from({ length: 3 }).map((_, i) => <Skeleton key={i} className="my-2 h-12 w-full" />)}
          {!isPending && data?.length === 0 && <li className="py-6 text-sm text-muted-foreground">No broadcast has used this destination yet.</li>}
          {data?.map((h) => (
            <li key={h.run_id} className="border-b border-border py-3 last:border-b-0">
              <div className="flex items-center justify-between gap-2">
                <Link to={`/broadcasts/${h.broadcast_id}`} className="truncate font-medium hover:text-brand">{h.broadcast_name}</Link>
                <span className={cn('text-xs capitalize', h.status === 'failed' ? 'text-status-fail' : h.status === 'live' ? 'text-status-live' : 'text-muted-foreground')}>{h.status}</span>
              </div>
              <p className="tabular text-xs text-muted-foreground">
                {timeAgo(h.started_at)}
                {h.bytes_sent > 0 && `, ${formatBytes(h.bytes_sent)} sent`}
                {h.reconnect_count > 0 && `, ${h.reconnect_count} ${h.reconnect_count === 1 ? 'reconnect' : 'reconnects'}`}
              </p>
              {h.last_error && <p className="mt-1 text-xs text-status-fail">{h.last_error}</p>}
            </li>
          ))}
        </ol>
      </SheetContent>
    </Sheet>
  )
}
