import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowRightLeft, CheckCircle2, Copy, KeyRound, Loader2, ServerCog, XCircle } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { api, ApiError } from '@/lib/api'
import { formatBytes } from '@/lib/format'

interface Summary {
  version: string
  name: string
  counts: Record<string, number>
  media_bytes: number
  playlists: { id: string; name: string; origin: string; status: string; channels: number; bytes: number }[]
}
interface PlaylistStatus { id: string; name: string; status: string; channels: number; expected: number; error?: string }
interface MigrationStatus {
  state: 'running' | 'succeeded' | 'failed'
  step: 'copying' | 'restoring' | 'playlists' | 'done'
  message: string
  from: string
  bytes: number
  playlists?: PlaylistStatus[]
  safety_copy?: string
}

const msg = (e: Error) => (e instanceof ApiError ? (Object.values(e.fields)[0]?.[0] ?? e.message) : e.message)

/** The old server: a key another server uses to copy this one. */
export function MigrationKeyCard() {
  const [key, setKey] = useState<{ key: string; expires_at: string } | null>(null)
  const create = useMutation({
    mutationFn: () => api.post<{ key: string; expires_at: string }>('system/migration/key', {}),
    onSuccess: setKey,
    onError: (e) => toast.error(msg(e)),
  })
  const origin = window.location.origin
  return (
    <section className="rounded-lg border border-border bg-surface px-5 py-4">
      <div className="flex items-start gap-3">
        <KeyRound className="mt-0.5 size-5 shrink-0 text-muted-foreground" />
        <div className="min-w-0 flex-1 space-y-3">
          <div>
            <h2 className="font-medium">Let another server copy this one</h2>
            <p className="text-[0.8125rem] text-muted-foreground">
              Moving to a new server? Make a migration key here, then on the new server open Settings → Backup → Move from another server and
              enter this server’s address and the key. It copies everything by itself — accounts, settings, sources, destinations, broadcasts, media
              and every IPTV playlist in full. The key is never sent over the network: each request is signed with it and everything is encrypted
              with it both ways, even over plain HTTP. It works for 24 hours; revoke it any time under API tokens.
            </p>
          </div>
          {!key ? (
            <Button variant="outline" onClick={() => create.mutate()} disabled={create.isPending}>
              {create.isPending ? <Loader2 className="animate-spin" /> : <KeyRound />} Make a migration key
            </Button>
          ) : (
            <div className="space-y-2 rounded-md border border-border p-3">
              <p className="text-xs text-status-warn">Copy it now: it isn’t shown again. Anyone with it can copy this whole server until it expires.</p>
              <div className="flex gap-2">
                <Input readOnly value={key.key} className="font-mono text-xs" onFocus={(e) => e.currentTarget.select()} aria-label="Migration key" />
                <Button variant="outline" onClick={() => { void navigator.clipboard.writeText(key.key); toast.success('Copied') }}><Copy /> Copy</Button>
              </div>
              <p className="text-xs text-muted-foreground">
                This server’s address: <span className="font-mono text-foreground [overflow-wrap:anywhere]">{origin}</span> · valid until {new Date(key.expires_at).toLocaleString()}
              </p>
            </div>
          )}
        </div>
      </div>
    </section>
  )
}

/** The new server: connect to the old one and copy everything. */
export function MigrationMoveCard() {
  const [address, setAddress] = useState('')
  const [key, setKey] = useState('')
  const [media, setMedia] = useState(true)
  const [summary, setSummary] = useState<Summary | null>(null)
  const [confirm, setConfirm] = useState('')
  const [started, setStarted] = useState(false)
  const qc = useQueryClient()

  const connect = useMutation({
    mutationFn: () => api.post<Summary>('system/migration/connect', { address, key }),
    onSuccess: setSummary,
    onError: (e) => toast.error(msg(e)),
  })
  const start = useMutation({
    mutationFn: () => api.post<MigrationStatus>('system/migration', { address, key, media, confirm }),
    onSuccess: () => { setStarted(true); void qc.invalidateQueries({ queryKey: ['system', 'migration'] }) },
    onError: (e) => toast.error(msg(e)),
  })
  const status = useQuery({
    queryKey: ['system', 'migration'],
    queryFn: async () => {
      const res = await fetch('/api/v1/system/migration', { credentials: 'same-origin', headers: { Accept: 'application/json' } })
      if (res.status === 401) return { migration: null, signedOut: true }
      const body = await res.json()
      return { migration: (body.data?.migration ?? null) as MigrationStatus | null, signedOut: false }
    },
    refetchInterval: (q) => {
      const d = q.state.data
      if (d?.signedOut) return false // the restore signed everyone out
      if (!d?.migration) return started ? 2000 : false
      return d.migration.state === 'running' || d.migration.step === 'playlists' ? 2000 : false
    },
  })
  const st = status.data?.migration
  const signedOut = status.data?.signedOut
  const [dismissed, setDismissed] = useState(false)
  const showProgress = started || (!!st && !dismissed)

  return (
    <section className="rounded-lg border border-border bg-surface px-5 py-4">
      <div className="flex items-start gap-3">
        <ArrowRightLeft className="mt-0.5 size-5 shrink-0 text-muted-foreground" />
        <div className="min-w-0 flex-1 space-y-4">
          <div>
            <h2 className="font-medium">Move from another server</h2>
            <p className="text-[0.8125rem] text-muted-foreground">
              Copies everything from your old Streamly server onto this one, over an encrypted link. <b className="font-medium text-foreground">This server’s
              data is replaced</b> (a copy is kept), and afterwards you sign in with an account from the old server. IPTV playlists, however big, keep
              copying in the background after that. Both servers need the same Streamly version or this one newer.
            </p>
          </div>

          {!summary && !showProgress && (
            <form className="grid gap-3 sm:grid-cols-[1fr_1.4fr_auto] sm:items-end" onSubmit={(e) => { e.preventDefault(); connect.mutate() }}>
              <div className="space-y-1.5">
                <Label htmlFor="mg-address">Old server address</Label>
                <Input id="mg-address" value={address} onChange={(e) => setAddress(e.target.value)} placeholder="203.0.113.10:3000" autoComplete="off" />
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="mg-key">Migration key</Label>
                <Input id="mg-key" type="password" value={key} onChange={(e) => setKey(e.target.value)} placeholder="smig_…" autoComplete="off" className="font-mono" />
              </div>
              <Button type="submit" disabled={!address || !key || connect.isPending}>
                {connect.isPending ? <Loader2 className="animate-spin" /> : <ServerCog />} Connect
              </Button>
            </form>
          )}

          {summary && !showProgress && (
            <div className="space-y-3 rounded-md border border-border p-3">
              <p className="text-sm">
                Connected to <b className="font-medium">{summary.name || address}</b> (Streamly {summary.version}). It has:
              </p>
              <ul className="grid grid-cols-2 gap-x-6 gap-y-0.5 text-[0.8125rem] text-muted-foreground sm:grid-cols-3">
                {[['users', 'accounts'], ['broadcasts', 'broadcasts'], ['sources', 'sources'], ['destinations', 'destinations'], ['media', 'media items']].map(([k, l]) => (
                  <li key={k}><span className="tabular text-foreground">{summary.counts[k] ?? 0}</span> {l}</li>
                ))}
                <li><span className="tabular text-foreground">{summary.playlists?.length ?? 0}</span> IPTV playlists</li>
              </ul>
              {(summary.playlists?.length ?? 0) > 0 && (
                <ul className="max-h-40 space-y-0.5 overflow-auto text-xs text-muted-foreground">
                  {summary.playlists.map((p) => (
                    <li key={p.id} className="flex justify-between gap-3">
                      <span className="truncate">{p.name}</span>
                      <span className="tabular shrink-0">{p.status === 'ready' ? `${p.channels.toLocaleString()} channels · ${formatBytes(p.bytes)}` : p.status}</span>
                    </li>
                  ))}
                </ul>
              )}
              <label className="flex items-start gap-2.5 text-sm">
                <Checkbox checked={media} onCheckedChange={(c) => setMedia(!!c)} className="mt-0.5" />
                <span>Copy media files <span className="block text-xs text-muted-foreground">{formatBytes(summary.media_bytes)} of logos, images, videos and fonts.</span></span>
              </label>
              <div className="flex flex-wrap items-end gap-2">
                <div className="space-y-1.5">
                  <Label htmlFor="mg-confirm">Type MOVE to replace this server’s data</Label>
                  <Input id="mg-confirm" value={confirm} onChange={(e) => setConfirm(e.target.value)} className="w-48" autoComplete="off" />
                </div>
                <Button variant="destructive" disabled={confirm !== 'MOVE' || start.isPending} onClick={() => start.mutate()}>
                  {start.isPending && <Loader2 className="animate-spin" />} Start moving
                </Button>
                <Button variant="ghost" onClick={() => { setSummary(null); setConfirm('') }}>Cancel</Button>
              </div>
            </div>
          )}

          {showProgress && (
            <div className="space-y-3 rounded-md border border-border p-3 text-sm">
              <div className="flex items-start gap-2">
                {signedOut ? <CheckCircle2 className="mt-0.5 size-4 text-status-live" />
                  : !st || st.state === 'running' || st.step === 'playlists' ? <Loader2 className="mt-0.5 size-4 animate-spin" />
                  : st.state === 'succeeded' ? <CheckCircle2 className="mt-0.5 size-4 text-status-live" /> : <XCircle className="mt-0.5 size-4 text-status-fail" />}
                <div className="min-w-0">
                  <p>{signedOut ? 'The data is restored. Sign in with an account from the old server to follow the IPTV playlists.' : st?.message ?? 'Starting…'}</p>
                  {st && st.step === 'copying' && st.state === 'running' && <p className="text-xs text-muted-foreground">{formatBytes(st.bytes)} received from {st.from}</p>}
                  {signedOut && <Button size="sm" className="mt-2" onClick={() => window.location.assign('/login')}>Sign in</Button>}
                  {(st?.state === 'failed' || st?.step === 'done') && (
                    <Button size="sm" variant="outline" className="mt-2" onClick={() => { setStarted(false); setDismissed(true); setSummary(null); setConfirm('') }}>
                      {st.state === 'failed' ? 'Try again' : 'Done'}
                    </Button>
                  )}
                </div>
              </div>
              {!signedOut && st?.playlists && st.playlists.length > 0 && (
                <ul className="space-y-1.5">
                  {st.playlists.map((p) => {
                    const pct = p.expected > 0 ? Math.min(100, Math.round((p.channels / p.expected) * 100)) : p.status === 'ready' ? 100 : 0
                    return (
                      <li key={p.id} className="space-y-1">
                        <div className="flex justify-between gap-3 text-xs">
                          <span className="truncate">{p.name}</span>
                          <span className={`tabular shrink-0 ${p.status === 'failed' ? 'text-status-fail' : 'text-muted-foreground'}`}>
                            {p.status === 'ready' ? `${p.channels.toLocaleString()} channels` : p.status === 'failed' ? (p.error || 'failed') : `${p.channels.toLocaleString()} / ${p.expected.toLocaleString()}`}
                          </span>
                        </div>
                        <div className="h-1 overflow-hidden rounded-full bg-muted">
                          <div className={`h-full ${p.status === 'failed' ? 'bg-status-fail' : 'bg-primary'}`} style={{ width: `${pct}%` }} />
                        </div>
                      </li>
                    )
                  })}
                </ul>
              )}
            </div>
          )}
        </div>
      </div>
    </section>
  )
}
