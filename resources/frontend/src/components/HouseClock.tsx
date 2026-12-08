import { useEffect, useState } from 'react'
import { format } from 'date-fns'
import { cn } from '@/lib/utils'

/** A broadcast-style house clock: local time with seconds, tabular figures. */
export function HouseClock({ className, showDate }: { className?: string; showDate?: boolean }) {
  const [now, setNow] = useState(() => new Date())
  useEffect(() => {
    const id = window.setInterval(() => setNow(new Date()), 1000)
    return () => window.clearInterval(id)
  }, [])
  return (
    <time dateTime={now.toISOString()} className={cn('tabular', className)}>
      {showDate && <span className="mr-2 text-muted-foreground">{format(now, 'EEE d MMM')}</span>}
      {format(now, 'HH:mm:ss')}
    </time>
  )
}
