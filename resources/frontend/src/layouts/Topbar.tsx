import { LogOut, Monitor, Moon, Sun } from 'lucide-react'
import { useNavigate } from 'react-router'
import { HouseClock } from '@/components/HouseClock'
import { Wordmark } from '@/components/Wordmark'
import { Avatar, AvatarFallback } from '@/components/ui/avatar'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuLabel,
  DropdownMenuRadioGroup, DropdownMenuRadioItem, DropdownMenuSeparator, DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { useLogout, useSession } from '@/features/auth/api'
import { NotificationBell } from '@/features/notifications/NotificationBell'
import { useSystemTally, type TallyState } from '@/hooks/use-system-tally'
import { cn } from '@/lib/utils'
import { usePreferences, type ThemePreference } from '@/stores/preferences'

const TALLY: Record<TallyState, { bar: string; label: string }> = {
  live: { bar: 'bg-status-live', label: 'On air' },
  warn: { bar: 'bg-status-warn', label: 'Reconnecting' },
  fail: { bar: 'bg-status-fail', label: 'Attention needed' },
  idle: { bar: 'bg-border-strong', label: 'Standby' },
}

/** 2px strip across the very top: the whole room's on-air state at a glance. */
export function TallyStrip() {
  const { state } = useSystemTally()
  return <div aria-hidden className={cn('h-0.5 w-full transition-colors duration-500', TALLY[state].bar)} />
}

export function Topbar() {
  const tally = useSystemTally()

  return (
    <header className="flex h-12 shrink-0 items-center gap-3 border-b border-border bg-surface px-3 md:px-5">
      <span className="md:hidden"><Wordmark compact /></span>
      <div className="flex min-w-0 items-center gap-2 text-xs text-muted-foreground">
        <span className={cn('size-2 shrink-0 rounded-full', TALLY[tally.state].bar)} aria-hidden />
        <span className="truncate">{TALLY[tally.state].label}</span>
        <span className="tabular shrink-0 text-subtle-foreground">{tally.live} live</span>
      </div>

      <div className="ml-auto flex items-center gap-1 sm:gap-3">
        <HouseClock showDate className="hidden text-[0.8125rem] font-medium sm:block" />
        <div className="hidden h-5 w-px bg-border sm:block" />
        <NotificationBell />
        <span className="hidden sm:contents"><ThemeMenu /></span>
        <UserMenu />
      </div>
    </header>
  )
}

function ThemeMenu() {
  const theme = usePreferences((s) => s.theme)
  const setTheme = usePreferences((s) => s.setTheme)
  const Icon = theme === 'light' ? Sun : theme === 'dark' ? Moon : Monitor
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="ghost" size="icon-sm" aria-label="Theme" className="text-muted-foreground">
          <Icon />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-40">
        <DropdownMenuRadioGroup value={theme} onValueChange={(v) => setTheme(v as ThemePreference)}>
          <DropdownMenuRadioItem value="dark"><Moon /> Dark</DropdownMenuRadioItem>
          <DropdownMenuRadioItem value="light"><Sun /> Light</DropdownMenuRadioItem>
          <DropdownMenuRadioItem value="system"><Monitor /> System</DropdownMenuRadioItem>
        </DropdownMenuRadioGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

/** Theme choices inside the account menu, for phones (no room for the theme button). */
function ThemeChoices() {
  const theme = usePreferences((s) => s.theme)
  const setTheme = usePreferences((s) => s.setTheme)
  return (
    <div className="sm:hidden">
      <DropdownMenuSeparator />
      <DropdownMenuLabel className="text-xs font-normal text-muted-foreground">Theme</DropdownMenuLabel>
      <DropdownMenuRadioGroup value={theme} onValueChange={(v) => setTheme(v as ThemePreference)}>
        <DropdownMenuRadioItem value="dark"><Moon /> Dark</DropdownMenuRadioItem>
        <DropdownMenuRadioItem value="light"><Sun /> Light</DropdownMenuRadioItem>
        <DropdownMenuRadioItem value="system"><Monitor /> System</DropdownMenuRadioItem>
      </DropdownMenuRadioGroup>
    </div>
  )
}

function initials(name: string) {
  return name.split(/\s+/).filter(Boolean).slice(0, 2).map((p) => p[0]?.toUpperCase()).join('') || '?'
}

function UserMenu() {
  const { data: session } = useSession()
  const logout = useLogout()
  const navigate = useNavigate()
  if (!session) return null
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="ghost" size="icon-sm" aria-label="Account" className="rounded-full">
          <Avatar className="size-7">
            <AvatarFallback className="bg-brand-soft text-[0.6875rem] font-semibold text-brand">
              {initials(session.user.name)}
            </AvatarFallback>
          </Avatar>
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-60">
        <DropdownMenuLabel className="font-normal">
          <p className="truncate font-medium">{session.user.name}</p>
          <p className="truncate text-xs text-muted-foreground">{session.user.email}</p>
          <p className="mt-1 text-xs text-subtle-foreground capitalize">{session.roles.join(', ')}</p>
        </DropdownMenuLabel>
        <DropdownMenuSeparator />
        <DropdownMenuItem onSelect={() => navigate('/settings')}>Settings</DropdownMenuItem>
        <ThemeChoices />
        <DropdownMenuItem
          onSelect={() => logout.mutate(undefined, { onSettled: () => navigate('/login', { replace: true }) })}
        >
          <LogOut /> Sign out
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
