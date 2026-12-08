import { Bell } from 'lucide-react'
import { useNavigate } from 'react-router'
import { Button } from '@/components/ui/button'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { timeAgo } from '@/lib/format'
import { cn } from '@/lib/utils'
import { useInbox, useMarkRead } from './api'

const DOT = { info: 'bg-status-scheduled', warning: 'bg-status-warn', critical: 'bg-status-fail' } as const

export function NotificationBell() {
  const { data } = useInbox()
  const mark = useMarkRead()
  const navigate = useNavigate()
  const unread = data?.unread ?? 0
  return (
    <Popover>
      <PopoverTrigger asChild>
        <Button variant="ghost" size="icon-sm" aria-label={unread ? `Notifications, ${unread} unread` : 'Notifications'} className="relative text-muted-foreground">
          <Bell />
          {unread > 0 && <span className="tabular absolute -top-0.5 -right-0.5 grid h-4 min-w-4 place-items-center rounded-full bg-brand px-1 text-[0.625rem] font-semibold text-primary-foreground">{unread > 99 ? '99+' : unread}</span>}
        </Button>
      </PopoverTrigger>
      <PopoverContent align="end" className="w-96 bg-popover p-0">
        <div className="flex items-center justify-between border-b border-border px-4 py-2.5">
          <p className="text-sm font-medium">Notifications</p>
          {unread > 0 && <button type="button" className="text-xs text-muted-foreground hover:text-foreground" onClick={() => mark.mutate('all')}>Mark all as read</button>}
        </div>
        <ul className="max-h-[26rem] overflow-y-auto">
          {!data?.items.length && <li className="px-4 py-8 text-center text-sm text-muted-foreground">You're all caught up.</li>}
          {data?.items.map((n) => (
            <li key={n.id}>
              <button type="button" className={cn('flex w-full gap-3 border-b border-border px-4 py-3 text-left last:border-b-0 hover:bg-accent/50', n.read && 'opacity-60')}
                onClick={() => { if (!n.read) mark.mutate(n.id); if (n.link) navigate(n.link) }}>
                <span className={cn('mt-1.5 size-2 shrink-0 rounded-full', DOT[n.severity])} aria-label={n.severity} />
                <span className="min-w-0 flex-1">
                  <span className="block text-[0.8125rem] font-medium">{n.title}</span>
                  {n.body && <span className="line-clamp-2 block text-xs text-muted-foreground">{n.body}</span>}
                  <span className="block text-2xs text-subtle-foreground">{timeAgo(n.created_at)}</span>
                </span>
              </button>
            </li>
          ))}
        </ul>
      </PopoverContent>
    </Popover>
  )
}
