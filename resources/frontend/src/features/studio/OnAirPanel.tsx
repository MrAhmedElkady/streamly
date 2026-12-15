import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ExternalLink, Layers, Loader2, MonitorPlay, RotateCcw } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { Link } from 'react-router'
import { toast } from 'sonner'
import { StatusDot } from '@/components/StatusDot'
import { Button } from '@/components/ui/button'
import { useCan } from '@/features/auth/api'
import { BroadcastControls } from '@/features/broadcasts/BroadcastActions'
import { broadcastsKey, isActive, useBroadcast, useBroadcastAction, useBroadcasts } from '@/features/broadcasts/api'
import { LiveTextPanel } from '@/features/broadcasts/LiveTextPanel'
import { useEncodingProfiles } from '@/features/destinations/api'
import { useServers } from '@/features/servers/api'
import { useSources } from '@/features/sources/api'
import { useNow } from '@/hooks/use-realtime'
import { api } from '@/lib/api'
import { formatBitrate, formatDuration, timeMs } from '@/lib/format'
import { useLive } from '@/stores/live'
import type { Broadcast } from '@/types/api'
import { Field, Section } from './fields'
import { useStudio } from './store'

const selectClass = 'h-8 w-full rounded-md border border-input bg-surface-sunken/60 px-2 text-xs disabled:opacity-60'

interface AdjustBody { encoding_profile_id?: string; primary_source_id?: string; overlay_template_id?: string }

function useAdjust(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: AdjustBody) => api.post<{ broadcast: Broadcast; restarted: boolean }>(`broadcasts/${id}/adjust`, body),
    onSuccess: (r) => {
      qc.setQueryData(['broadcasts', id], r.broadcast)
      qc.invalidateQueries({ queryKey: broadcastsKey })
    },
  })
}

/** Studio → On air: run a broadcast and change what it airs without leaving the editor. */
export function OnAirPanel({ templateId }: { templateId: string }) {
  const { data: list, isPending } = useBroadcasts()
  const servers = useServers().data
  const serverOf = (b: Broadcast) => !servers || servers.length < 2 ? '' : ` · on ${(servers.find((x) => x.id === b.server_id) ?? servers.find((x) => x.kind === 'local'))?.name ?? ''}`
  const storageKey = `studio.onair.${templateId}`
  const [picked, setPicked] = useState<string>(() => localStorage.getItem(storageKey) ?? '')

  // Default: a broadcast that already uses this overlay, else one on air, else the first.
  const selectedId = useMemo(() => {
    if (!list?.length) return ''
    if (picked && list.some((b) => b.id === picked)) return picked
    return (list.find((b) => b.overlay_template_id === templateId) ?? list.find((b) => isActive(b.status)) ?? list[0]).id
  }, [list, picked, templateId])

  const choose = (id: string) => {
    setPicked(id)
    localStorage.setItem(storageKey, id)
  }

  if (isPending) return <p className="flex items-center gap-2 p-4 text-xs text-muted-foreground"><Loader2 className="size-3.5 animate-spin" /> Loading broadcasts…</p>
  if (!list?.length) {
    return (
      <div className="space-y-3 p-4 text-sm">
        <p className="text-muted-foreground">No broadcasts yet. Create one to put this overlay on air.</p>
        <Button asChild size="sm" variant="outline"><Link to="/broadcasts">Go to broadcasts</Link></Button>
      </div>
    )
  }
  return (
    <div>
      <Section title="Broadcast">
        <select aria-label="Broadcast" className={selectClass} value={selectedId} onChange={(e) => choose(e.target.value)}>
          {list.map((b) => (
            <option key={b.id} value={b.id}>{b.name}{isActive(b.status) ? ' (on air)' : ''}{b.overlay_template_id === templateId ? ' · uses this overlay' : ''}{serverOf(b)}</option>
          ))}
        </select>
      </Section>
      {selectedId && <Controls key={selectedId} id={selectedId} templateId={templateId} />}
    </div>
  )
}

function Controls({ id, templateId }: { id: string; templateId: string }) {
  const { data: b } = useBroadcast(id)
  const profiles = useEncodingProfiles()
  const sources = useSources()
  const adjust = useAdjust(id)
  const restart = useBroadcastAction()
  const canControl = useCan('broadcasts.control')
  const dirty = useStudio((s) => s.dirty)
  const bgSource = useStudio((s) => s.backgroundSourceId)
  const liveApply = useStudio((s) => s.liveApply)
  const progress = useLive((s) => s.progress[id])
  const now = useNow()

  const primary = b?.sources.find((s) => s.role === 'primary')?.source_id ?? ''
  const [profile, setProfile] = useState('')
  const [source, setSource] = useState('')
  useEffect(() => { if (b) { setProfile(b.encoding_profile_id); setSource(primary) } }, [b?.encoding_profile_id, primary]) // eslint-disable-line react-hooks/exhaustive-deps

  if (!b) return <p className="flex items-center gap-2 p-4 text-xs text-muted-foreground"><Loader2 className="size-3.5 animate-spin" /> Loading…</p>

  const active = isActive(b.status)
  const usesThis = b.overlay_template_id === templateId
  const run = b.current_run
  const liveFor = run?.live_at ? Math.max(0, Math.floor((now - (timeMs(run.live_at) ?? now)) / 1000)) : 0
  // The overlay is compiled when FFmpeg starts, so saves after that need a restart.
  // Saves go on air by themselves; only a change that needs a restart (and
  // saves made while it was off) leave the broadcast behind.
  const lastApply = liveApply[id]
  const stale = active && usesThis && !!run && (lastApply ? !lastApply.applied : false)
  const changed = profile !== b.encoding_profile_id || source !== primary

  const send = (body: AdjustBody, done: string) =>
    adjust.mutate(body, {
      onSuccess: (r) => toast.success(done, { description: r.restarted ? 'The broadcast restarts to apply it (a few seconds off air).' : 'Used from the next start.' }),
      onError: (e) => toast.error(e.message, { duration: 8000 }),
    })

  return (
    <>
      <Section title="Status">
        <div className="flex items-center justify-between gap-2">
          <StatusDot status={b.status} className="text-sm" />
          {b.status === 'live' && <span className="tabular text-xs text-muted-foreground">{formatDuration(liveFor * 1000)}</span>}
        </div>
        {active && progress && (
          <dl className="grid grid-cols-3 gap-2 text-center">
            <Stat label="Bitrate" value={formatBitrate(progress.bitrate_kbps)} />
            <Stat label="FPS" value={progress.fps ? progress.fps.toFixed(0) : '—'} />
            <Stat label="Speed" value={progress.speed ? `${progress.speed.toFixed(2)}×` : '—'} warn={!!progress.speed && progress.speed < 0.95} />
          </dl>
        )}
        {run?.outputs?.length ? (
          <ul className="space-y-1 text-xs">
            {run.outputs.map((o) => {
              const d = b.destinations.find((x) => x.destination_id === o.destination_id)
              return (
                <li key={o.destination_id} className="flex items-center justify-between gap-2">
                  <span className="truncate">{d?.destination.name ?? 'Destination'}</span>
                  <span className={o.status === 'live' ? 'text-status-live' : o.status === 'failed' ? 'text-status-fail' : 'text-status-warn'}>{o.status}</span>
                </li>
              )
            })}
          </ul>
        ) : null}
        <div className="flex flex-wrap items-center gap-2">
          <BroadcastControls broadcast={b} size="sm" />
          <Button asChild variant="ghost" size="sm"><Link to={`/broadcasts/${b.id}`}><ExternalLink /> Details</Link></Button>
        </div>
      </Section>

      <Section title="Overlay">
        {usesThis ? (
          <>
            <p className="flex items-center gap-2 text-xs text-status-live"><Layers className="size-3.5" /> This overlay is on this broadcast.</p>
            {dirty && active && <p className="text-xs text-muted-foreground">Save to put your changes on air. Logos, images, shapes and text change live, without a restart.</p>}
            {lastApply?.applied && !dirty && <p className="text-xs text-muted-foreground">Your last save is on air.</p>}
            {stale && !dirty && (
              <div className="space-y-2 rounded-md border border-status-warn/40 bg-status-warn/10 p-2.5 text-xs">
                <p>Your last save is not on air yet. {lastApply?.reason}</p>
                {canControl && (
                  <Button size="sm" variant="outline" disabled={restart.isPending}
                    onClick={() => restart.mutate({ id, action: 'restart' }, { onSuccess: () => toast.success('Restarting with the new overlay'), onError: (e) => toast.error(e.message) })}>
                    <RotateCcw /> Restart to apply
                  </Button>
                )}
              </div>
            )}
            {canControl && (
              <Button size="sm" variant="ghost" className="text-muted-foreground" disabled={adjust.isPending} onClick={() => send({ overlay_template_id: '' }, 'Overlay removed')}>
                Remove from broadcast
              </Button>
            )}
          </>
        ) : (
          <>
            <p className="text-xs text-muted-foreground">{b.overlay_template_id ? 'This broadcast uses another overlay.' : 'This broadcast has no overlay.'}</p>
            {canControl && (
              <Button size="sm" disabled={adjust.isPending || dirty} title={dirty ? 'Save the overlay first' : undefined}
                onClick={() => send({ overlay_template_id: templateId }, 'Overlay put on the broadcast')}>
                <Layers /> Use this overlay{active ? ' now' : ''}
              </Button>
            )}
            {dirty && <p className="text-xs text-status-warn">Save the overlay first.</p>}
          </>
        )}
      </Section>

      <Section title="Picture">
        <Field label="Quality (encoding profile)">
          <select className={selectClass} value={profile} disabled={!canControl} onChange={(e) => setProfile(e.target.value)}>
            {profiles.data?.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
          </select>
        </Field>
        <Field label="Source">
          <select className={selectClass} value={source} disabled={!canControl} onChange={(e) => setSource(e.target.value)}>
            {sources.data?.map((s) => <option key={s.id} value={s.id}>{s.name}</option>)}
          </select>
        </Field>
        {changed && canControl && (
          <div className="flex flex-wrap items-center gap-2">
            <Button size="sm" disabled={adjust.isPending}
              onClick={() => send({ ...(profile !== b.encoding_profile_id && { encoding_profile_id: profile }), ...(source !== primary && { primary_source_id: source }) }, 'Changes saved')}>
              {adjust.isPending && <Loader2 className="animate-spin" />}{active ? 'Apply and restart' : 'Save'}
            </Button>
            <Button size="sm" variant="ghost" onClick={() => { setProfile(b.encoding_profile_id); setSource(primary) }}>Cancel</Button>
          </div>
        )}
        {changed && active && <p className="text-xs text-muted-foreground">Applying restarts the broadcast; viewers lose the picture for a few seconds.</p>}
        {primary && bgSource !== primary && (
          <Button size="sm" variant="outline" onClick={() => useStudio.getState().setBackgroundSource(primary)}>
            <MonitorPlay /> Show this source on the canvas
          </Button>
        )}
      </Section>

      {b.status === 'live' && usesThis && <div className="p-3"><LiveTextPanel broadcast={b} /></div>}
    </>
  )
}

function Stat({ label, value, warn }: { label: string; value: string; warn?: boolean }) {
  return (
    <div className="rounded-md border border-border bg-surface-sunken/40 px-1.5 py-1.5">
      <dt className="text-2xs text-muted-foreground">{label}</dt>
      <dd className={warn ? 'tabular text-xs font-medium text-status-warn' : 'tabular text-xs font-medium'}>{value}</dd>
    </div>
  )
}
