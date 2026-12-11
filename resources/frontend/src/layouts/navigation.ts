import {
  BarChart3, BookOpenText, CalendarClock, Clapperboard, FolderOpen, LayoutDashboard, ListVideo, type LucideIcon,
  Radio, Send, Server, Settings, SlidersHorizontal, Users, Waypoints,
} from 'lucide-react'

export interface NavItem {
  to: string
  label: string
  icon: LucideIcon
  permission?: string
}

export interface NavGroup {
  label: string | null
  items: NavItem[]
}

export const NAVIGATION: NavGroup[] = [
  { label: null, items: [{ to: '/', label: 'Overview', icon: LayoutDashboard }] },
  {
    label: 'Broadcasting',
    items: [
      { to: '/broadcasts', label: 'Broadcasts', icon: Radio, permission: 'broadcasts.view' },
      { to: '/studio', label: 'Studio', icon: Clapperboard, permission: 'overlays.view' },
      { to: '/schedules', label: 'Schedules', icon: CalendarClock, permission: 'broadcasts.view' },
    ],
  },
  {
    label: 'Library',
    items: [
      { to: '/sources', label: 'Sources', icon: Waypoints, permission: 'sources.view' },
      { to: '/playlists', label: 'IPTV playlists', icon: ListVideo, permission: 'sources.view' },
      { to: '/destinations', label: 'Destinations', icon: Send, permission: 'destinations.view' },
      { to: '/media', label: 'Media', icon: FolderOpen, permission: 'media.view' },
    ],
  },
  {
    label: 'Operations',
    items: [
      { to: '/servers', label: 'Servers', icon: Server, permission: 'servers.view' },
      { to: '/analytics', label: 'Analytics', icon: BarChart3, permission: 'analytics.view' },
      { to: '/accounts', label: 'Accounts', icon: Users, permission: 'users.manage' },
      { to: '/api-docs', label: 'API and MCP', icon: BookOpenText, permission: 'api_tokens.manage' },
    ],
  },
]

export const SETTINGS_ITEM: NavItem = { to: '/settings', label: 'Settings', icon: Settings }
export const PRESETS_ICON = SlidersHorizontal
