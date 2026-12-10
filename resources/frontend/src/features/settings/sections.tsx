import { Download, Loader2, MoreHorizontal, Plus, Upload } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { toast } from 'sonner'
import { ConfirmDialog } from '@/components/ConfirmDialog'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { useEncodingProfiles } from '@/features/destinations/api'
import { useChannelMutations, useChannels, type Channel, type ChannelsMeta, type EventType } from '@/features/notifications/api'
import { useTemplates } from '@/features/studio/api'
import { api, ApiError } from '@/lib/api'
import { timeAgo } from '@/lib/format'
import { useCan } from '@/features/auth/api'
import { useSaveSetting, useSettings, type SettingsData } from './api'

export function Row({ label, hint, children }: { label: string; hint: string; children: React.ReactNode }) {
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

const select = 'h-[var(--control-h)] rounded-md border border-input bg-surface-sunken/60 px-2 text-sm'

export function GeneralSettings() {
  const { data } = useSettings()
  const save = useSaveSetting('general')
  const can = useCan('settings.manage')
  const [v, setV] = useState<SettingsData['settings']['general'] | null>(null)
  useEffect(() => { if (data) setV(data.settings.general) }, [data])
  if (!v) return null
  const tzs = (Intl as unknown as { supportedValuesOf: (k: string) => string[] }).supportedValuesOf?.('timeZone') ?? ['UTC']
  return (
    <div className="max-w-4xl rounded-lg border border-border bg-surface">
      <Row label="Installation name" hint="Shown in notifications and the browser tab.">
        <Input value={v.instance_name} disabled={!can} onChange={(e) => setV({ ...v, instance_name: e.target.value })} className="max-w-sm" />
      </Row>
      <Row label="Default time zone" hint="Used for new schedules and overlay clocks.">
        <select className={select} value={v.timezone} disabled={!can} onChange={(e) => setV({ ...v, timezone: e.target.value })}>{tzs.map((t) => <option key={t}>{t}</option>)}</select>
      </Row>
      {can && <div className="flex justify-end px-5 py-3"><Button size="sm" disabled={save.isPending} onClick={() => save.mutate(v, { onSuccess: () => toast.success('Settings saved'), onError: (e) => toast.error(e.message) })}>Save</Button></div>}
    </div>
  )
}

export function BroadcastDefaultsSettings() {
  const { data } = useSettings()
  const profiles = useEncodingProfiles()
  const templates = useTemplates()
  const save = useSaveSetting('broadcast_defaults')
  const can = useCan('settings.manage')
  const [v, setV] = useState<SettingsData['settings']['broadcast_defaults'] | null>(null)
  useEffect(() => { if (data) setV(data.settings.broadcast_defaults) }, [data])
  if (!v) return null
  const r = v.recovery
  return (
    <div className="max-w-4xl rounded-lg border border-border bg-surface">
      <Row label="Output profile" hint="Preselected for new broadcasts.">
        <select className={select} value={v.encoding_profile_id} disabled={!can} onChange={(e) => setV({ ...v, encoding_profile_id: e.target.value })}>
          <option value="">Choose each time</option>
          {profiles.data?.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
        </select>
      </Row>
      <Row label="Several destinations" hint="How a new broadcast sends to more than one destination.">
        <select className={select} value={v.output_strategy} disabled={!can} onChange={(e) => setV({ ...v, output_strategy: e.target.value as 'auto' })}>
          <option value="auto">Independent connections</option><option value="tee">Single process</option><option value="fanout">Always independent</option>
        </select>
      </Row>
      <Row label="Overlay" hint="Attached to new broadcasts.">
        <select className={select} value={v.overlay_template_id} disabled={!can} onChange={(e) => setV({ ...v, overlay_template_id: e.target.value })}>
          <option value="">No overlay</option>
          {templates.data?.map((t) => <option key={t.id} value={t.id}>{t.name}</option>)}
        </select>
      </Row>
      <Row label="Recovery" hint="Restarts after failures. Waits double from the first delay up to the maximum.">
        <label className="flex items-center gap-2 text-sm"><Switch checked={r.enabled} disabled={!can} onCheckedChange={(enabled) => setV({ ...v, recovery: { ...r, enabled } })} />On</label>
        {[['max_attempts', 'Max attempts (0 = unlimited)'], ['initial_backoff_secs', 'First wait (s)'], ['max_backoff_secs', 'Longest wait (s)']].map(([k, l]) => (
          <label key={k} className="flex items-center gap-1.5 text-xs text-muted-foreground">{l}
            <Input type="number" className="tabular h-8 w-20" disabled={!can} value={(r as unknown as Record<string, number>)[k]}
              onChange={(e) => setV({ ...v, recovery: { ...r, [k]: Number(e.target.value) } })} />
          </label>
        ))}
      </Row>
      {can && <div className="flex justify-end px-5 py-3"><Button size="sm" disabled={save.isPending} onClick={() => save.mutate(v, {
        onSuccess: () => toast.success('Defaults saved'),
        onError: (e) => toast.error(e instanceof ApiError ? (Object.values(e.fields)[0]?.[0] ?? e.message) : e.message),
      })}>Save</Button></div>}
    </div>
  )
}

const TYPE_LABEL = { email: 'Email', telegram: 'Telegram', webhook: 'Webhook' }

export function NotificationSettings() {
  const { data, isError } = useChannels()
  const { remove, test } = useChannelMutations()
  const [editing, setEditing] = useState<Channel | null | undefined>(undefined)
  if (isError) return <p className="text-sm text-muted-foreground">Couldn't load your notification channels.</p>
  return (
    <div className="max-w-4xl space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="max-w-[60ch] text-sm text-muted-foreground">
          The bell menu always shows your notifications. Channels also send the events you choose to Telegram, email or a webhook.
          {data?.staff ? ' Each channel covers every account or only your own broadcasts.' : ' You only get alerts about your own broadcasts and plan.'}
        </p>
        <Button size="sm" onClick={() => setEditing(null)}><Plus /> Add channel</Button>
      </div>
      <div className="rounded-lg border border-border bg-surface">
        {!data?.channels.length && <p className="px-5 py-6 text-sm text-muted-foreground">No channels yet. Add Telegram or email to hear when a broadcast fails, goes live or your plan is about to end.</p>}
        {data?.channels.map((c) => (
          <div key={c.id} className="flex flex-wrap items-center gap-x-6 gap-y-1 border-b border-border px-5 py-3 last:border-b-0">
            <div className="min-w-0 flex-1">
              <p className="font-medium">{c.name} <span className="text-xs font-normal text-muted-foreground">{TYPE_LABEL[c.type]}, {c.hint}</span></p>
              <p className="text-xs text-muted-foreground">
                {c.events.length} {c.events.length === 1 ? 'event' : 'events'}
                {data.staff ? (c.all_accounts ? ', every account' : ', your broadcasts only') : ''}
                {c.last_sent_at ? `, last sent ${timeAgo(c.last_sent_at)}` : ''}
              </p>
              {c.last_error && <p className="text-xs text-status-fail">{c.last_error}</p>}
            </div>
            {!c.enabled && <span className="text-xs text-status-warn">Off</span>}
            <DropdownMenu>
              <DropdownMenuTrigger asChild><Button variant="ghost" size="icon-sm" aria-label={`Actions for ${c.name}`}><MoreHorizontal /></Button></DropdownMenuTrigger>
              <DropdownMenuContent align="end">
                <DropdownMenuItem onSelect={() => test.mutate(c.id, { onSuccess: (r) => (r.ok ? toast.success(r.message) : toast.error(r.message)) })}>Send a test</DropdownMenuItem>
                <DropdownMenuItem onSelect={() => setEditing(c)}>Edit</DropdownMenuItem>
                <ConfirmDialog trigger={<DropdownMenuItem onSelect={(e) => e.preventDefault()} className="text-status-fail">Delete</DropdownMenuItem>}
                  title={`Delete ${c.name}?`} description="Its delivery history is deleted too." confirmLabel="Delete channel" destructive onConfirm={() => remove.mutate(c.id)} />
              </DropdownMenuContent>
            </DropdownMenu>
          </div>
        ))}
      </div>
      {data && <ChannelDialog channel={editing} meta={data} onClose={() => setEditing(undefined)} />}
    </div>
  )
}

const DEFAULT_EVENTS = ['broadcast.failed', 'broadcast.reconnecting', 'destination.failed', 'source.unavailable', 'account.expiring', 'account.expired']

function ChannelDialog({ channel, meta, onClose }: { channel: Channel | null | undefined; meta: ChannelsMeta; onClose: () => void }) {
  const open = channel !== undefined
  const { save } = useChannelMutations()
  const [type, setType] = useState<'email' | 'telegram' | 'webhook'>('telegram')
  const [name, setName] = useState('')
  const [cfg, setCfg] = useState<Record<string, string>>({})
  const [chosen, setChosen] = useState<string[]>([])
  const [throttle, setThrottle] = useState(5)
  const [enabled, setEnabled] = useState(true)
  const [allAccounts, setAllAccounts] = useState(true)
  const { events } = meta
  useEffect(() => {
    if (!open) return
    setType(channel?.type ?? 'telegram')
    setName(channel?.name ?? '')
    setCfg({})
    setChosen(channel?.events ?? [...DEFAULT_EVENTS, ...(meta.staff ? ['server.offline'] : [])])
    setThrottle(Math.round((channel?.throttle_seconds ?? 300) / 60))
    setEnabled(channel?.enabled ?? true)
    setAllAccounts(channel?.all_accounts ?? true)
  }, [open, channel, meta.staff])
  const config = type === 'email' ? { to: (cfg.to ?? '').split(',').map((s) => s.trim()).filter(Boolean) }
    : type === 'telegram' ? { bot_token: cfg.bot_token ?? '', chat_id: cfg.chat_id ?? '' }
    : { url: cfg.url ?? '', secret: cfg.secret ?? '' }
  const touched = Object.values(cfg).some(Boolean)
  const submit = () => save.mutate({
    id: channel?.id, type, name, config: channel && !touched ? undefined : config, events: chosen, throttle_seconds: throttle * 60, enabled,
    ...(meta.staff ? { all_accounts: allAccounts } : {}),
  }, {
    onSuccess: () => { toast.success('Channel saved'); onClose() },
    onError: (e) => toast.error(e instanceof ApiError ? (Object.values(e.fields)[0]?.[0] ?? e.message) : e.message),
  })
  const field = (k: string, label: string, placeholder: string, secret = false) => (
    <div className="space-y-1.5">
      <Label htmlFor={`ch-${k}`}>{label}</Label>
      <Input id={`ch-${k}`} type={secret ? 'password' : 'text'} autoComplete="off" placeholder={channel ? 'Leave empty to keep the current value' : placeholder}
        value={cfg[k] ?? ''} onChange={(e) => setCfg({ ...cfg, [k]: e.target.value })} />
    </div>
  )
  const groups: { label: string; items: EventType[] }[] = [
    { label: 'Broadcasts', items: events.filter((e) => /^(broadcast|destination|source|schedule)\./.test(e.type)) },
    { label: 'Your plan', items: events.filter((e) => e.type.startsWith('account.')) },
    { label: 'Servers', items: events.filter((e) => e.staff) },
  ].filter((g) => g.items.length > 0)
  const toggle = (t: string, on: boolean) => setChosen((x) => (on ? [...x, t] : x.filter((y) => y !== t)))
  return (
    <Dialog open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto bg-popover sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>{channel ? 'Edit channel' : 'Add a notification channel'}</DialogTitle>
          <DialogDescription>Tokens and secrets are encrypted and never shown again.</DialogDescription>
        </DialogHeader>
        <div className="space-y-4">
          {!channel && (
            <div className="flex rounded-md border border-input p-0.5">
              {(['telegram', 'email', 'webhook'] as const).map((t) => (
                <button key={t} type="button" aria-pressed={type === t} onClick={() => setType(t)}
                  className={`h-8 flex-1 rounded-[4px] text-sm ${type === t ? 'bg-accent text-foreground' : 'text-muted-foreground'}`}>{TYPE_LABEL[t]}</button>
              ))}
            </div>
          )}
          <div className="space-y-1.5"><Label htmlFor="ch-name">Name</Label><Input id="ch-name" value={name} onChange={(e) => setName(e.target.value)} placeholder={type === 'telegram' ? 'My Telegram' : 'My email'} /></div>
          {type === 'telegram' && <>
            {field('chat_id', 'Chat id', '123456789, -1001234567890 or @channel')}
            {field('bot_token', meta.telegram_bot ? 'Bot token (optional)' : 'Bot token', meta.telegram_bot ? 'Empty: send through the Streamly bot' : '123456:ABC… from @BotFather', true)}
            <p className="text-xs text-muted-foreground">
              {meta.telegram_bot
                ? 'Leave the bot token empty to get messages from the Streamly bot: start a chat with it first so it may write to you.'
                : 'Create a bot with @BotFather, start a chat with it (or add it to your group or channel), then enter its token here.'}
              {' '}Your chat id: message @userinfobot. A channel can use @channelname if the bot is an admin there.
            </p>
          </>}
          {type === 'email' && <>
            {field('to', 'Send to', 'me@example.com, team@example.com')}
            {!meta.mail_configured && <p className="text-xs text-status-warn">This server has no email server set up yet (MAIL_* settings), so email can't be sent until it does.</p>}
          </>}
          {type === 'webhook' && <>{field('url', 'URL', 'https://example.com/hooks/streamly')}{field('secret', 'Signing secret', 'At least 16 characters', true)}
            <p className="text-xs text-muted-foreground">Each request has X-Streamly-Timestamp and X-Streamly-Signature: sha256=HMAC(secret, timestamp + "." + body).</p></>}
          {meta.staff && (
            <div className="space-y-1.5">
              <Label id="channel-scope-label">Which broadcasts</Label>
              <div role="radiogroup" aria-labelledby="channel-scope-label" className="flex rounded-md border border-input p-0.5">
                {[{ v: true, l: 'Every account' }, { v: false, l: 'Only mine' }].map((o) => (
                  <button key={o.l} type="button" role="radio" aria-checked={allAccounts === o.v} onClick={() => setAllAccounts(o.v)}
                    className={`h-8 flex-1 rounded-[4px] text-sm ${allAccounts === o.v ? 'bg-accent text-foreground' : 'text-muted-foreground'}`}>{o.l}</button>
                ))}
              </div>
            </div>
          )}
          {groups.map((g) => (
            <div key={g.label} className="space-y-2">
              <p className="text-sm font-medium">{g.label}</p>
              <div className="grid gap-2">
                {g.items.map((e) => (
                  <label key={e.type} className="flex items-center gap-2.5 text-sm">
                    <Checkbox checked={chosen.includes(e.type)} onCheckedChange={(c) => toggle(e.type, !!c)} />
                    <span className="flex-1">{e.label}</span>
                    {e.severity === 'critical' && <span className="text-2xs text-status-fail">critical</span>}
                  </label>
                ))}
              </div>
            </div>
          ))}
          <div className="flex flex-wrap items-center gap-2 text-sm">
            At most one message per event every
            <Input type="number" min={0} max={1440} className="tabular h-8 w-20" value={throttle} onChange={(e) => setThrottle(Number(e.target.value))} aria-label="Throttle minutes" />
            minutes
          </div>
          {channel && <label className="flex items-center gap-2.5 text-sm"><Switch checked={enabled} onCheckedChange={setEnabled} />Enabled</label>}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>Cancel</Button>
          <Button onClick={submit} disabled={save.isPending || !name.trim() || chosen.length === 0}>{save.isPending && <Loader2 className="animate-spin" />}Save channel</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

export function ImportExportSettings() {
  const file = useRef<HTMLInputElement>(null)
  const [results, setResults] = useState<{ name: string; created: boolean; error?: string }[] | null>(null)
  const canImport = useCan('broadcasts.manage')
  const onFile = async (f: File) => {
    try {
      const json = JSON.parse(await f.text())
      setResults(await api.post('broadcasts-import', json))
    } catch (e) {
      toast.error(e instanceof SyntaxError ? "That file isn't valid JSON." : (e as Error).message)
    }
  }
  return (
    <div className="max-w-4xl rounded-lg border border-border bg-surface">
      <Row label="Export broadcasts" hint="A JSON file with every broadcast's configuration. Stream keys and source URLs are not included.">
        <Button variant="outline" size="sm" asChild><a href="/api/v1/broadcasts-export"><Download /> Download export</a></Button>
      </Row>
      {canImport && (
        <Row label="Import broadcasts" hint="Sources, destinations, profiles and overlays are matched by name in this installation; create them first.">
          <input ref={file} type="file" accept="application/json,.json" hidden onChange={(e) => { const f = e.target.files?.[0]; if (f) onFile(f); e.target.value = '' }} />
          <Button variant="outline" size="sm" onClick={() => file.current?.click()}><Upload /> Choose a file</Button>
          {results && (
            <ul className="w-full space-y-1 pt-2 text-sm">
              {results.map((r, i) => <li key={i} className={r.created ? 'text-status-live' : 'text-status-fail'}>{r.name}: {r.created ? 'created' : r.error}</li>)}
            </ul>
          )}
        </Row>
      )}
    </div>
  )
}

export function ServerSettings() {
  const { data } = useSettings()
  const can = useCan('settings.manage')
  if (data && !data.environment) {
    return <p className="text-sm text-muted-foreground">{can ? 'Server settings are unavailable.' : 'Only users who can change settings see the server configuration.'}</p>
  }
  const env = data?.environment ?? {}
  const rows: [string, string, unknown][] = [
    ['FFmpeg', 'STREAMLY_FFMPEG_PATH', env.ffmpeg_path], ['FFprobe', 'STREAMLY_FFPROBE_PATH', env.ffprobe_path],
    ['Media folder', 'STREAMLY_MEDIA_ROOT', env.media_root], ['Graceful stop', 'STREAMLY_STOP_GRACE_SECONDS', `${env.stop_grace_seconds} s`],
    ['Broadcast limit', 'STREAMLY_MAX_CONCURRENT_RUNS', env.max_concurrent_runs],
    ['Private addresses allowed', 'STREAMLY_EGRESS_ALLOW', (env.egress_allow as string[] | null)?.join(', ') || 'None'],
    ['Session length', 'SESSION_LIFETIME', `${env.session_lifetime_minutes} min`], ['Public URL', 'APP_URL', env.app_url],
    ['Email', 'MAIL_HOST', env.mail_configured ? 'Configured' : 'Not configured'],
  ]
  return (
    <div className="max-w-4xl rounded-lg border border-border bg-surface">
      <p className="border-b border-border px-5 py-3 text-sm text-muted-foreground">These come from the server's environment (.env) and are read-only here. Change them on the server and restart Streamly.</p>
      <dl className="divide-y divide-border">
        {rows.map(([label, key, value]) => (
          <div key={key} className="grid grid-cols-[14rem_1fr] gap-4 px-5 py-2.5 text-[0.8125rem]">
            <dt><span className="block">{label}</span><span className="font-mono text-2xs text-subtle-foreground">{key}</span></dt>
            <dd className="break-all">{String(value ?? '—')}</dd>
          </div>
        ))}
      </dl>
    </div>
  )
}
