import { Check } from 'lucide-react'
import { Page, PageHeader } from '@/components/PageHeader'
import { StatusDot } from '@/components/StatusDot'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { useCan, useSession } from '@/features/auth/api'
import { BroadcastDefaultsSettings, GeneralSettings, ImportExportSettings, NotificationSettings, ServerSettings } from './sections'
import { ApiTokens } from './ApiTokens'
import { HardwareSettings } from './HardwareSettings'
import { BackupSettings } from './BackupSettings'
import { ServerAdmin } from './ServerAdmin'
import { TeamSettings } from './TeamSettings'
import { TelegramSettings } from './TelegramSettings'
import { UpdateSettings } from './UpdateSettings'
import { parseTime } from '@/lib/format'
import { cn } from '@/lib/utils'
import { ACCENTS, usePreferences, type Density, type ThemePreference } from '@/stores/preferences'
import type { MyAccount } from '@/types/api'

export function SettingsPage() {
  const canUpdate = useCan('system.update')
  const canManage = useCan('settings.manage')
  const canTokens = useCan('api_tokens.manage')
  const canNotify = useCan('notifications.manage')
  const canTeam = useCan('team.manage')
  return (
    <>
      <PageHeader title="Settings" description="Appearance is saved in this browser; everything else applies to the whole installation." />
      <Page>
        <Tabs defaultValue="appearance" className="gap-6">
          <TabsList>
            <TabsTrigger value="appearance">Appearance</TabsTrigger>
            {canManage && <TabsTrigger value="general">General</TabsTrigger>}
            {canManage && <TabsTrigger value="defaults">Broadcast defaults</TabsTrigger>}
            {canNotify && <TabsTrigger value="notifications">Notifications</TabsTrigger>}
            {canNotify && <TabsTrigger value="telegram">Telegram</TabsTrigger>}
            <TabsTrigger value="transfer">Import and export</TabsTrigger>
            {canManage && <TabsTrigger value="server">Server</TabsTrigger>}
            {canManage && <TabsTrigger value="hardware">Hardware</TabsTrigger>}
            {canUpdate && <TabsTrigger value="updates">Updates</TabsTrigger>}
            {canUpdate && <TabsTrigger value="backup">Backup</TabsTrigger>}
            {canTeam && <TabsTrigger value="team">Team</TabsTrigger>}
            {canTokens && <TabsTrigger value="tokens">API tokens</TabsTrigger>}
            <TabsTrigger value="account">Account</TabsTrigger>
          </TabsList>
          <TabsContent value="appearance"><AppearanceSettings /></TabsContent>
          {canManage && <TabsContent value="general"><GeneralSettings /></TabsContent>}
          {canManage && <TabsContent value="defaults"><BroadcastDefaultsSettings /></TabsContent>}
          {canNotify && <TabsContent value="notifications"><NotificationSettings /></TabsContent>}
          {canNotify && <TabsContent value="telegram"><TelegramSettings /></TabsContent>}
          <TabsContent value="transfer"><ImportExportSettings /></TabsContent>
          {canManage && <TabsContent value="hardware"><HardwareSettings /></TabsContent>}
          {canManage && <TabsContent value="server" className="space-y-4">{canUpdate && <ServerAdmin />}<ServerSettings /></TabsContent>}
          {canUpdate && <TabsContent value="updates"><UpdateSettings /></TabsContent>}
          {canUpdate && <TabsContent value="backup"><BackupSettings /></TabsContent>}
          {canTeam && <TabsContent value="team"><TeamSettings /></TabsContent>}
          {canTokens && <TabsContent value="tokens"><ApiTokens /></TabsContent>}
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
      {data.account && !data.account.all_accounts && <PlanRows account={data.account} />}
    </div>
  )
}

function PlanRows({ account }: { account: MyAccount }) {
  const p = account.plan
  const u = account.usage
  const of = (used: number, max?: number) => (max ? `${used} of ${max}` : `${used}`)
  return (
    <>
      <Row label="Plan" hint="Ask the account owner to change or renew it.">
        <span>{p?.name ?? 'No plan (unlimited)'}</span>
      </Row>
      <Row label="Expires" hint="Broadcasts stop when the plan expires.">
        <span className={cn(account.expired && 'text-status-fail')}>
          {account.expires_at ? `${account.expired ? 'Expired ' : ''}${parseTime(account.expires_at).toLocaleDateString()}` : 'Never'}
        </span>
      </Row>
      <Row label="Usage" hint="What you use now, against your plan.">
        <ul className="grid gap-1 text-[0.8125rem] sm:grid-cols-2">
          <li>On air: {of(u.live_broadcasts, p?.max_live_broadcasts)}</li>
          <li>Broadcasts: {of(u.broadcasts, p?.max_broadcasts)}</li>
          <li>Sources: {of(u.sources, p?.max_sources)}</li>
          <li>Destinations: {of(u.destinations, p?.max_destinations)}</li>
          <li>Storage: {Math.round(u.storage_bytes / 1048576)} MB{p?.max_storage_mb ? ` of ${p.max_storage_mb} MB` : ''}</li>
          <li>Top quality: {p?.max_height ? `${p.max_height}p` : 'Any'}{p?.max_bitrate_kbps ? `, ${p.max_bitrate_kbps} kb/s` : ''}</li>
        </ul>
      </Row>
    </>
  )
}
