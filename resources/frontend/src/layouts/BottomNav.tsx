import { Clapperboard, LayoutDashboard, Menu, Radio, Waypoints, type LucideIcon } from 'lucide-react'
import { useState } from 'react'
import { NavLink, useLocation } from 'react-router'
import { Wordmark } from '@/components/Wordmark'
import { Sheet, SheetContent, SheetTitle } from '@/components/ui/sheet'
import { useSession } from '@/features/auth/api'
import { useSystemTally } from '@/hooks/use-system-tally'
import { cn } from '@/lib/utils'
import { SidebarNav } from './Sidebar'

interface Tab { to: string; label: string; icon: LucideIcon; permission?: string }

// The four places people go most on a phone; everything else is under More.
const TABS: Tab[] = [
  { to: '/', label: 'Overview', icon: LayoutDashboard },
  { to: '/broadcasts', label: 'Broadcasts', icon: Radio, permission: 'broadcasts.view' },
  { to: '/sources', label: 'Sources', icon: Waypoints, permission: 'sources.view' },
  { to: '/studio', label: 'Studio', icon: Clapperboard, permission: 'overlays.view' },
]

/** Phone navigation: a tab bar at the bottom, within thumb reach. */
export function BottomNav() {
  const perms = useSession().data?.permissions ?? []
  const [more, setMore] = useState(false)
  const { pathname } = useLocation()
  const { live } = useSystemTally()
  const tabs = TABS.filter((t) => !t.permission || perms.includes('*') || perms.includes(t.permission))
  const inTabs = tabs.some((t) => (t.to === '/' ? pathname === '/' : pathname.startsWith(t.to)))
  const item = 'relative flex min-w-0 flex-1 flex-col items-center justify-center gap-0.5 pt-1.5 text-[0.6875rem] font-medium transition-colors'
  return (
    <>
      <nav aria-label="Main" className="shrink-0 border-t border-border bg-surface pb-[env(safe-area-inset-bottom)] md:hidden">
        <div className="flex h-14">
          {tabs.map((t) => (
            <NavLink key={t.to} to={t.to} end={t.to === '/'}
              className={({ isActive }) => cn(item, isActive ? 'text-brand' : 'text-muted-foreground')}>
              {({ isActive }) => (
                <>
                  <span aria-hidden className={cn('absolute top-0 h-0.5 w-8 rounded-b-full bg-brand transition-opacity', isActive ? 'opacity-100' : 'opacity-0')} />
                  <span className="relative">
                    <t.icon className="size-5" aria-hidden />
                    {t.to === '/broadcasts' && live > 0 && (
                      <span className="tabular absolute -top-1 -right-2.5 grid h-3.5 min-w-3.5 place-items-center rounded-full bg-status-live px-1 text-[0.5625rem] font-semibold text-white">{live}</span>
                    )}
                  </span>
                  <span className="truncate">{t.label}</span>
                </>
              )}
            </NavLink>
          ))}
          <button type="button" onClick={() => setMore(true)} className={cn(item, !inTabs ? 'text-brand' : 'text-muted-foreground')}>
            <span aria-hidden className={cn('absolute top-0 h-0.5 w-8 rounded-b-full bg-brand transition-opacity', !inTabs ? 'opacity-100' : 'opacity-0')} />
            <Menu className="size-5" aria-hidden />
            <span>More</span>
          </button>
        </div>
      </nav>
      <Sheet open={more} onOpenChange={setMore}>
        <SheetContent side="left" className="w-72 max-w-[85vw] gap-0 bg-surface p-0 pt-[env(safe-area-inset-top)]">
          <SheetTitle className="flex h-12 items-center border-b border-border px-4"><Wordmark /></SheetTitle>
          <SidebarNav collapsed={false} onNavigate={() => setMore(false)} />
        </SheetContent>
      </Sheet>
    </>
  )
}
