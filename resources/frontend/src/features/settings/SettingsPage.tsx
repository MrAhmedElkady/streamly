import { Check } from 'lucide-react'
import { Page, PageHeader } from '@/components/PageHeader'
import { StatusDot } from '@/components/StatusDot'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { useCan, useSession } from '@/features/auth/api'
import { BroadcastDefaultsSettings, GeneralSettings, ImportExportSettings, NotificationSettings, ServerSettings } from './sections'
import { UpdateSettings } from './UpdateSettings'
import { cn } from '@/lib/utils'
import { ACCENTS, usePreferences, type Density, type ThemePreference } from '@/stores/preferences'

export function SettingsPage() {
  const canUpdate = useCan('system.update')
  return (
    <>
      <PageHeader title="Settings" description="Appearance is saved in this browser; everything else applies to the whole installation." />
      <Page>
        <Tabs defaultValue="appearance" className="gap-6">
          <TabsList className="flex-wrap">
            <TabsTrigger value="appearance">Appearance</TabsTrigger>
            <TabsTrigger value="general">General</TabsTrigger>
            <TabsTrigger value="defaults">Broadcast defaults</TabsTrigger>
            <TabsTrigger value="notifications">Notifications</TabsTrigger>
            <TabsTrigger value="transfer">Import and export</TabsTrigger>
            <TabsTrigger value="server">Server</TabsTrigger>
            {canUpdate && <TabsTrigger value="updates">Updates</TabsTrigger>}
            <TabsTrigger value="account">Account</TabsTrigger>
          </TabsList>
          <TabsContent value="appearance"><AppearanceSettings /></TabsContent>
          <TabsContent value="general"><GeneralSettings /></TabsContent>
          <TabsContent value="defaults"><BroadcastDefaultsSettings /></TabsContent>
          <TabsContent value="notifications"><NotificationSettings /></TabsContent>
          <TabsContent value="transfer"><ImportExportSettings /></TabsContent>
          <TabsContent value="server"><ServerSettings /></TabsContent>
          {canUpdate && <TabsContent value="updates"><UpdateSettings /></TabsContent>}
          <TabsContent value="account"><AccountSettings /></TabsContent>
        </Tabs>
      </Page>
    </>
  )
}

function Row({ label, hint, children }: { label: string; hint: string; children: React.ReactNode }) {
  return (
    <div className="grid gap-3 border-b border-border px-5 py-4 last:border-b-0 md:grid-cols-[16rem_1fr] md:gap-8">
      <div>
        <p className="font-medium">{label}</p>
        <p className="text-[0.8125rem] text-muted-foreground">{hint}</p>
      </div>
      <div className="flex flex-wrap items-center gap-2">{children}</div>
    </div>
  )
}

function Choice<T extends string>({ value, current, onSelect, children }: { value: T; current: T; onSelect: (v: T) => void; children: React.ReactNode }) {
  const active = value === current
  return (
    <Button
      variant="outline"
      size="sm"
      aria-pressed={active}
      onClick={() => onSelect(value)}
      className={cn(active && 'border-brand bg-brand-soft text-foreground hover:bg-brand-soft')}
    >
      {children}
    </Button>
  )
}

function AppearanceSettings() {
  const p = usePreferences()
  return (
    <div className="max-w-4xl rounded-lg border border-border bg-surface">
      <Row label="Theme" hint="System follows your operating system.">
        {(['dark', 'light', 'system'] as ThemePreference[]).map((t) => (
          <Choice key={t} value={t} current={p.theme} onSelect={p.setTheme}>
            <span className="capitalize">{t}</span>
          </Choice>
        ))}
      </Row>
      <Row label="Accent color" hint="Used for primary actions, focus and selection.">
        {ACCENTS.map((a) => (
          <button
            key={a.value}
            type="button"
            onClick={() => p.setAccent(a.value)}
            aria-pressed={p.accent === a.value}
            aria-label={a.label}
            title={a.label}
            className="grid size-8 place-items-center rounded-full ring-offset-2 ring-offset-surface outline-none focus-visible:ring-2 focus-visible:ring-ring"
            style={{ backgroundColor: a.swatch }}
          >
            {p.accent === a.value && <Check className="size-4 text-black/70" />}
          </button>
        ))}
      </Row>
      <Row label="Density" hint="Compact fits more rows in tables and logs.">
        {(['comfortable', 'compact'] as Density[]).map((d) => (
          <Choice key={d} value={d} current={p.density} onSelect={p.setDensity}>
            <span className="capitalize">{d}</span>
          </Choice>
        ))}
      </Row>
      <Row label="Collapsed sidebar" hint="Show icons only. Labels appear on hover.">
        <Switch id="sidebar" checked={p.sidebarCollapsed} onCheckedChange={p.toggleSidebar} />
        <Label htmlFor="sidebar" className="text-muted-foreground">{p.sidebarCollapsed ? 'On' : 'Off'}</Label>
      </Row>
      <Row label="Status colors" hint="How broadcast states look everywhere in Streamly.">
        <div className="flex flex-wrap gap-x-5 gap-y-2">
          {(['live', 'scheduled', 'reconnecting', 'failed', 'stopped'] as const).map((s) => (
            <StatusDot key={s} status={s} />
          ))}
        </div>
      </Row>
    </div>
  )
}

function AccountSettings() {
  const { data } = useSession()
  if (!data) return null
  return (
    <div className="max-w-4xl rounded-lg border border-border bg-surface">
      <Row label="Name" hint="Shown in the audit log and the account menu."><span>{data.user.name}</span></Row>
      <Row label="Email" hint="Used to sign in."><span>{data.user.email}</span></Row>
      <Row label="Roles" hint="Roles decide what you can see and change."><span className="capitalize">{data.roles.join(', ')}</span></Row>
      <Row label="Time zone" hint="Schedules are shown in this zone."><span>{data.user.timezone}</span></Row>
    </div>
  )
}
