import { PanelLeftClose, PanelLeftOpen } from 'lucide-react'
import { NavLink } from 'react-router'
import { Wordmark } from '@/components/Wordmark'
import { Button } from '@/components/ui/button'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { useSession } from '@/features/auth/api'
import { cn } from '@/lib/utils'
import { usePreferences } from '@/stores/preferences'
import { NAVIGATION, SETTINGS_ITEM, type NavItem } from './navigation'

function allowed(perms: string[], item: NavItem) {
  return !item.permission || perms.includes('*') || perms.includes(item.permission)
}

export function SidebarNav({ collapsed, onNavigate }: { collapsed: boolean; onNavigate?: () => void }) {
  const perms = useSession().data?.permissions ?? []
  return (
    <nav aria-label="Main" className="flex flex-1 flex-col gap-5 overflow-y-auto px-2 py-3">
      {NAVIGATION.map((group, i) => {
        const items = group.items.filter((item) => allowed(perms, item))
        if (items.length === 0) return null
        return (
          <div key={group.label ?? i} className="flex flex-col gap-0.5">
            {group.label && !collapsed && (
              <p className="px-2.5 pb-1 text-2xs font-medium text-subtle-foreground">{group.label}</p>
            )}
            {group.label && collapsed && <div className="mx-2.5 mb-1 h-px bg-border" />}
            {items.map((item) => (
              <SidebarLink key={item.to} item={item} collapsed={collapsed} onNavigate={onNavigate} />
            ))}
          </div>
        )
      })}
      <div className="mt-auto">
        <SidebarLink item={SETTINGS_ITEM} collapsed={collapsed} onNavigate={onNavigate} />
      </div>
    </nav>
  )
}

function SidebarLink({ item, collapsed, onNavigate }: { item: NavItem; collapsed: boolean; onNavigate?: () => void }) {
  const link = (
    <NavLink
      to={item.to}
      end={item.to === '/'}
      onClick={onNavigate}
      className={({ isActive }) =>
        cn(
          'group relative flex h-8 items-center gap-2.5 rounded-md px-2.5 text-[0.8125rem] text-muted-foreground transition-colors',
          'hover:bg-accent hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/60 focus-visible:outline-none',
          isActive && 'bg-accent text-foreground',
          collapsed && 'justify-center px-0',
        )
      }
    >
      {({ isActive }) => (
        <>
          {/* active marker: a short tally bar on the rail edge */}
          <span
            aria-hidden
            className={cn('absolute -left-2 h-4 w-[3px] rounded-r-full bg-brand transition-opacity', isActive ? 'opacity-100' : 'opacity-0')}
          />
          <item.icon className={cn('size-4 shrink-0', isActive && 'text-brand')} aria-hidden />
          {!collapsed && <span className="truncate">{item.label}</span>}
        </>
      )}
    </NavLink>
  )
  if (!collapsed) return link
  return (
    <Tooltip>
      <TooltipTrigger asChild>{link}</TooltipTrigger>
      <TooltipContent side="right">{item.label}</TooltipContent>
    </Tooltip>
  )
}

export function Sidebar() {
  const collapsed = usePreferences((s) => s.sidebarCollapsed)
  const toggle = usePreferences((s) => s.toggleSidebar)
  return (
    <aside
      className={cn(
        'hidden shrink-0 flex-col border-r border-border bg-surface transition-[width] duration-200 md:flex',
        collapsed ? 'w-14' : 'w-56',
      )}
    >
      <div className={cn('flex h-12 items-center border-b border-border px-4', collapsed && 'justify-center px-0')}>
        <Wordmark compact={collapsed} />
      </div>
      <SidebarNav collapsed={collapsed} />
      <div className={cn('border-t border-border p-2', collapsed && 'flex justify-center')}>
        <Button
          variant="ghost"
          size="icon-sm"
          onClick={toggle}
          aria-label={collapsed ? 'Expand sidebar' : 'Collapse sidebar'}
          className="text-muted-foreground"
        >
          {collapsed ? <PanelLeftOpen /> : <PanelLeftClose />}
        </Button>
      </div>
    </aside>
  )
}
