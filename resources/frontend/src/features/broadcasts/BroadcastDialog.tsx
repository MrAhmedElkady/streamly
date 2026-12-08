import { zodResolver } from '@hookform/resolvers/zod'
import { Loader2 } from 'lucide-react'
import { useEffect } from 'react'
import { Controller, useForm } from 'react-hook-form'
import { Link, useNavigate } from 'react-router'
import { toast } from 'sonner'
import { z } from 'zod'
import { applyServerErrors, FieldError } from '@/components/FieldError'
import { HealthBadge } from '@/components/HealthBadge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { platformLabel, useDestinations, useEncodingProfiles } from '@/features/destinations/api'
import { useSources } from '@/features/sources/api'
import { useTemplates } from '@/features/studio/api'
import { useServers } from '@/features/servers/api'
import { ApiError } from '@/lib/api'
import type { Broadcast } from '@/types/api'
import { useSaveBroadcast } from './api'

const schema = z.object({
  name: z.string().trim().min(1, 'Enter a name.').max(120),
  description: z.string().max(2000),
  encoding_profile_id: z.string().min(1, 'Choose an output profile.'),
  primary_source_id: z.string().min(1, 'Choose a source.'),
  fallback_source_ids: z.array(z.string()).max(5, 'Use at most 5 fallback sources.'),
  destination_ids: z.array(z.string()).min(1, 'Choose at least one destination.').max(20),
  destination_profiles: z.record(z.string(), z.string()),
  output_strategy: z.enum(['auto', 'tee', 'fanout']),
  overlay_template_id: z.string(),
  server_id: z.string(),
  recovery_enabled: z.boolean(),
  max_attempts: z.coerce.number<number>().int().min(0).max(1000),
  use_fallback_source: z.boolean(),
})
type Values = z.infer<typeof schema>

export function BroadcastDialog({ open, onOpenChange, broadcast }: { open: boolean; onOpenChange: (o: boolean) => void; broadcast?: Broadcast }) {
  const sources = useSources()
  const destinations = useDestinations()
  const profiles = useEncodingProfiles()
  const templates = useTemplates()
  const servers = useServers()
  const remotes = (servers.data ?? []).filter((x) => x.kind === 'remote')
  const save = useSaveBroadcast(broadcast?.id)
  const navigate = useNavigate()
  const form = useForm<Values>({ resolver: zodResolver(schema) })
  const { errors } = form.formState
  const primary = form.watch('primary_source_id')

  useEffect(() => {
    if (!open) return
    const defaultProfile = profiles.data?.find((p) => p.name.startsWith('720p 30'))?.id ?? profiles.data?.[0]?.id ?? ''
    form.reset({
      name: broadcast?.name ?? '',
      description: broadcast?.description ?? '',
      encoding_profile_id: broadcast?.encoding_profile_id ?? defaultProfile,
      primary_source_id: broadcast?.sources.find((s) => s.role === 'primary')?.source_id ?? '',
      fallback_source_ids: broadcast?.sources.filter((s) => s.role === 'fallback').map((s) => s.source_id) ?? [],
      destination_ids: broadcast?.destinations.map((d) => d.destination_id) ?? [],
      destination_profiles: Object.fromEntries((broadcast?.destinations ?? []).filter((d) => d.encoding_profile_id).map((d) => [d.destination_id, d.encoding_profile_id as string])),
      output_strategy: broadcast?.output_strategy ?? 'auto',
      overlay_template_id: broadcast?.overlay_template_id ?? '',
      server_id: broadcast?.server_id ?? '',
      recovery_enabled: broadcast?.recovery_policy.enabled ?? true,
      max_attempts: broadcast?.recovery_policy.max_attempts ?? 10,
      use_fallback_source: broadcast?.recovery_policy.use_fallback_source ?? true,
    })
  }, [open, broadcast, profiles.data, form])

  const onSubmit = form.handleSubmit((v) => {
    const base = broadcast?.recovery_policy ?? { initial_backoff_secs: 2, max_backoff_secs: 60, reset_after_secs: 300 }
    save.mutate(
      {
        name: v.name, description: v.description, encoding_profile_id: v.encoding_profile_id,
        primary_source_id: v.primary_source_id, fallback_source_ids: v.fallback_source_ids.filter((id) => id !== v.primary_source_id),
        destination_ids: v.destination_ids,
        destination_profiles: Object.fromEntries(Object.entries(v.destination_profiles).filter(([id, p]) => p && v.destination_ids.includes(id))),
        output_strategy: v.output_strategy,
        overlay_template_id: v.overlay_template_id || null,
        server_id: v.server_id || null,
        recovery_policy: {
          initial_backoff_secs: base.initial_backoff_secs, max_backoff_secs: base.max_backoff_secs, reset_after_secs: base.reset_after_secs,
          enabled: v.recovery_enabled, max_attempts: v.max_attempts, use_fallback_source: v.use_fallback_source,
        },
      },
      {
        onSuccess: (b) => {
          toast.success(broadcast ? 'Broadcast saved' : 'Broadcast created')
          onOpenChange(false)
          if (!broadcast) navigate(`/broadcasts/${b.id}`)
        },
        onError: (err) => {
          if (err instanceof ApiError && applyServerErrors(err.fields, form.setError as never)) return
          toast.error(err.message)
        },
      },
    )
  })

  const noSources = sources.data?.length === 0
  const noDestinations = destinations.data?.length === 0

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto bg-popover sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>{broadcast ? 'Edit broadcast' : 'New broadcast'}</DialogTitle>
          <DialogDescription>Pick what to broadcast, where it goes, and how it's encoded.</DialogDescription>
        </DialogHeader>

        {(noSources || noDestinations) && (
          <p className="rounded-md border border-status-warn/30 bg-status-warn/10 px-3 py-2 text-sm">
            You need at least one {noSources ? <Link className="underline" to="/sources">source</Link> : null}
            {noSources && noDestinations ? ' and one ' : ''}
            {noDestinations ? <Link className="underline" to="/destinations">destination</Link> : null} first.
          </p>
        )}

        <form id="broadcast-form" onSubmit={onSubmit} noValidate className="space-y-6">
          <div className="grid gap-4 sm:grid-cols-2">
            <div className="space-y-1.5 sm:col-span-2">
              <Label htmlFor="bc-name">Name</Label>
              <Input id="bc-name" placeholder="Friday night live" aria-invalid={!!errors.name} {...form.register('name')} />
              <FieldError message={errors.name?.message} />
            </div>
            <div className="space-y-1.5 sm:col-span-2">
              <Label htmlFor="bc-desc">Notes <span className="font-normal text-muted-foreground">(optional)</span></Label>
              <Textarea id="bc-desc" rows={2} {...form.register('description')} />
            </div>
          </div>

          <fieldset className="space-y-3">
            <legend className="text-sm font-medium">Source</legend>
            <Controller control={form.control} name="primary_source_id" render={({ field }) => (
              <Select value={field.value} onValueChange={field.onChange}>
                <SelectTrigger className="w-full" aria-invalid={!!errors.primary_source_id}><SelectValue placeholder="Choose a source" /></SelectTrigger>
                <SelectContent>
                  {sources.data?.map((s) => (
                    <SelectItem key={s.id} value={s.id}>
                      <span className="flex items-center gap-3">{s.name}<HealthBadge status={s.health_status} /></span>
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            )} />
            <FieldError message={errors.primary_source_id?.message} />
            {(sources.data?.length ?? 0) > 1 && (
              <div className="space-y-2">
                <p className="text-xs text-muted-foreground">Fallback sources, tried in order when the main source keeps failing:</p>
                <Controller control={form.control} name="fallback_source_ids" render={({ field }) => (
                  <div className="grid gap-1.5 sm:grid-cols-2">
                    {sources.data?.filter((s) => s.id !== primary).map((s) => (
                      <label key={s.id} className="flex items-center gap-2 text-sm">
                        <Checkbox
                          checked={field.value?.includes(s.id)}
                          onCheckedChange={(c) => field.onChange(c ? [...(field.value ?? []), s.id] : field.value.filter((x) => x !== s.id))}
                        />
                        <span className="truncate">{s.name}</span>
                      </label>
                    ))}
                  </div>
                )} />
              </div>
            )}
          </fieldset>

          <fieldset className="space-y-2">
            <legend className="text-sm font-medium">Destinations</legend>
            <Controller control={form.control} name="destination_ids" render={({ field }) => (
              <div className="divide-y divide-border rounded-md border border-border">
                {destinations.data?.map((d) => {
                  const checked = field.value?.includes(d.id)
                  return (
                    <div key={d.id} className="flex flex-wrap items-center gap-3 px-3 py-2 text-sm">
                      <label className="flex min-w-0 flex-1 items-center gap-3">
                        <Checkbox
                          checked={checked}
                          onCheckedChange={(c) => field.onChange(c ? [...(field.value ?? []), d.id] : field.value.filter((x) => x !== d.id))}
                        />
                        <span className="truncate">{d.name}</span>
                        <span className="text-xs text-muted-foreground">{platformLabel(d.platform)}</span>
                        {!d.enabled && <span className="text-xs text-status-warn">Disabled</span>}
                      </label>
                      {checked && (
                        <Controller control={form.control} name="destination_profiles" render={({ field: pf }) => (
                          <Select value={pf.value?.[d.id] || 'inherit'} onValueChange={(v) => pf.onChange({ ...pf.value, [d.id]: v === 'inherit' ? '' : v })}>
                            <SelectTrigger size="sm" className="h-7 w-52 text-xs" aria-label={`Output profile for ${d.name}`}><SelectValue /></SelectTrigger>
                            <SelectContent>
                              <SelectItem value="inherit">Same as broadcast</SelectItem>
                              {profiles.data?.map((p) => <SelectItem key={p.id} value={p.id}>{p.name}</SelectItem>)}
                            </SelectContent>
                          </Select>
                        )} />
                      )}
                    </div>
                  )
                })}
                {destinations.data?.length === 0 && <p className="px-3 py-2 text-sm text-muted-foreground">No destinations yet.</p>}
              </div>
            )} />
            <FieldError message={errors.destination_ids?.message ?? (errors.destination_profiles as { message?: string } | undefined)?.message} />
            <p className="text-xs text-muted-foreground">Destinations with the same profile share one encoder. Each extra profile adds an encoder and its CPU cost.</p>
          </fieldset>

          <fieldset className="space-y-2">
            <legend className="text-sm font-medium">Output</legend>
            <Controller control={form.control} name="encoding_profile_id" render={({ field }) => (
              <Select value={field.value} onValueChange={field.onChange}>
                <SelectTrigger aria-label="Encoding profile" className="w-full"><SelectValue placeholder="Choose a profile" /></SelectTrigger>
                <SelectContent>
                  {profiles.data?.map((p) => <SelectItem key={p.id} value={p.id}>{p.name}</SelectItem>)}
                </SelectContent>
              </Select>
            )} />
            <p className="text-xs text-muted-foreground">Passthrough sends the source as-is: lowest CPU, but the source must already be H.264/AAC.</p>
            <div className="space-y-1.5 pt-2">
              <Label htmlFor="broadcast-output-strategy">When there are several destinations</Label>
              <Controller control={form.control} name="output_strategy" render={({ field }) => (
                <Select value={field.value} onValueChange={field.onChange}>
                  <SelectTrigger id="broadcast-output-strategy" className="w-full"><SelectValue /></SelectTrigger>
                  <SelectContent>
                    <SelectItem value="auto">Keep each destination independent (recommended)</SelectItem>
                    <SelectItem value="tee">Single process, lowest overhead</SelectItem>
                    <SelectItem value="fanout">Always independent, even for one destination</SelectItem>
                  </SelectContent>
                </Select>
              )} />
              <p className="text-xs text-muted-foreground">
                {form.watch('output_strategy') === 'tee'
                  ? 'All destinations share one process. A destination that drops stays down until the broadcast restarts.'
                  : 'Each destination has its own connection. One that drops reconnects by itself while the others keep going.'}
              </p>
            </div>
          </fieldset>

          {remotes.length > 0 && (
            <fieldset className="space-y-2">
              <legend className="text-sm font-medium">Runs on</legend>
              <Controller control={form.control} name="server_id" render={({ field }) => (
                <Select value={field.value || 'local'} onValueChange={(v) => field.onChange(v === 'local' ? '' : v)}>
                  <SelectTrigger aria-label="Server that runs the broadcast" className="w-full"><SelectValue /></SelectTrigger>
                  <SelectContent>
                    <SelectItem value="local">This server</SelectItem>
                    {remotes.map((r) => <SelectItem key={r.id} value={r.id}>{r.name}{r.status !== 'online' ? ` (${r.status})` : ''}</SelectItem>)}
                  </SelectContent>
                </Select>
              )} />
              <p className="text-xs text-muted-foreground">Media, fonts and overlay files are sent to that server automatically when the broadcast starts.</p>
            </fieldset>
          )}

          <fieldset className="space-y-2">
            <legend className="text-sm font-medium">Overlay</legend>
            <Controller control={form.control} name="overlay_template_id" render={({ field }) => (
              <Select value={field.value || 'none'} onValueChange={(v) => field.onChange(v === 'none' ? '' : v)}>
                <SelectTrigger aria-label="Overlay" className="w-full"><SelectValue /></SelectTrigger>
                <SelectContent>
                  <SelectItem value="none">No overlay</SelectItem>
                  {templates.data?.map((t) => <SelectItem key={t.id} value={t.id}>{t.name}</SelectItem>)}
                </SelectContent>
              </Select>
            )} />
            <p className="text-xs text-muted-foreground">Overlays need re-encoding, so they don't work with the Passthrough profile. Design them in the <Link className="underline" to="/studio">Studio</Link>.</p>
          </fieldset>

          <fieldset className="space-y-3 rounded-md border border-border p-4">
            <legend className="px-1 text-sm font-medium">Recovery</legend>
            <Controller control={form.control} name="recovery_enabled" render={({ field }) => (
              <label className="flex items-center gap-2.5 text-sm"><Switch checked={field.value} onCheckedChange={field.onChange} />Restart automatically after a failure</label>
            )} />
            <div className="grid gap-4 sm:grid-cols-2">
              <div className="space-y-1.5">
                <Label htmlFor="bc-attempts">Max attempts</Label>
                <Input id="bc-attempts" type="number" min={0} max={1000} className="tabular" {...form.register('max_attempts')} />
                <p className="text-xs text-muted-foreground">0 keeps trying forever. Waits grow from 2 s to 60 s.</p>
              </div>
              <Controller control={form.control} name="use_fallback_source" render={({ field }) => (
                <label className="flex items-center gap-2.5 pt-6 text-sm"><Switch checked={field.value} onCheckedChange={field.onChange} />Switch to fallback sources</label>
              )} />
            </div>
          </fieldset>
        </form>

        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>Cancel</Button>
          <Button type="submit" form="broadcast-form" disabled={save.isPending}>
            {save.isPending && <Loader2 className="animate-spin" />}
            {broadcast ? 'Save broadcast' : 'Create broadcast'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
