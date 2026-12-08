import { create } from 'zustand'
import { persist } from 'zustand/middleware'

export type ThemePreference = 'dark' | 'light' | 'system'
export type Accent = 'signal' | 'teal' | 'violet' | 'amber' | 'slate'
export type Density = 'comfortable' | 'compact'

export const ACCENTS: { value: Accent; label: string; swatch: string }[] = [
  { value: 'signal', label: 'Signal blue', swatch: '#7a9ef0' },
  { value: 'teal', label: 'Teal', swatch: '#62bfb3' },
  { value: 'violet', label: 'Violet', swatch: '#a593f0' },
  { value: 'amber', label: 'Amber', swatch: '#e0aa55' },
  { value: 'slate', label: 'Slate', swatch: '#b8c0c9' },
]

interface PreferencesState {
  theme: ThemePreference
  accent: Accent
  density: Density
  sidebarCollapsed: boolean
  setTheme: (theme: ThemePreference) => void
  setAccent: (accent: Accent) => void
  setDensity: (density: Density) => void
  toggleSidebar: () => void
}

export const usePreferences = create<PreferencesState>()(
  persist(
    (set) => ({
      theme: 'dark',
      accent: 'signal',
      density: 'comfortable',
      sidebarCollapsed: false,
      setTheme: (theme) => set({ theme }),
      setAccent: (accent) => set({ accent }),
      setDensity: (density) => set({ density }),
      toggleSidebar: () => set((s) => ({ sidebarCollapsed: !s.sidebarCollapsed })),
    }),
    { name: 'streamly.preferences', version: 1 },
  ),
)

export function resolveTheme(theme: ThemePreference): 'dark' | 'light' {
  if (theme !== 'system') return theme
  return window.matchMedia('(prefers-color-scheme: light)').matches ? 'light' : 'dark'
}

/** Applies preferences to <html>; returns a cleanup for the system-theme listener. */
export function applyPreferences(p: Pick<PreferencesState, 'theme' | 'accent' | 'density'>) {
  const root = document.documentElement
  const apply = () => {
    const resolved = resolveTheme(p.theme)
    root.classList.toggle('dark', resolved === 'dark')
    root.classList.toggle('light', resolved === 'light')
  }
  apply()
  root.dataset.accent = p.accent
  root.dataset.density = p.density

  if (p.theme !== 'system') return () => {}
  const mq = window.matchMedia('(prefers-color-scheme: light)')
  mq.addEventListener('change', apply)
  return () => mq.removeEventListener('change', apply)
}
