import { useMutation, useQuery } from '@tanstack/react-query'
import { AlertTriangle, ArchiveRestore, CheckCircle2, Download, FileArchive, Loader2, XCircle } from 'lucide-react'
import { useRef, useState } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { uploadChunks } from '@/features/media/upload'
import { api, ApiError, csrfForForm } from '@/lib/api'
import { MigrationKeyCard, MigrationMoveCard } from './MigrationSettings'

interface Manifest {
  created_at: string
  version: string
  options: { media: boolean; iptv: boolean }
  counts: Record<string, number>
}
interface RestoreStatus { state: 'running' | 'succeeded' | 'failed'; message: string; safety_copy?: string }

const msg = (e: Error) => (e instanceof ApiError ? (Object.values(e.fields)[0]?.[0] ?? e.message) : e.message)

export function BackupSettings() {
  return (
    <div className="max-w-4xl space-y-4">
      <MigrationMoveCard />
      <MigrationKeyCard />
      <ExportCard />
      <RestoreCard />
    </div>
  )
}

function ExportCard() {
  const [pass, setPass] = useState('')
  const [again, setAgain] = useState('')
  const [media, setMedia] = useState(true)
  const [iptv, setIptv] = useState(true)
  const form = useRef<HTMLFormElement>(null)
  const token = useRef<HTMLInputElement>(null)
  const ok = pass.length >= 10 && pass === again
  const download = async () => {
    if (!ok || !form.current || !token.current) return
    token.current.value = await csrfForForm()
    form.current.submit() // the browser saves the stream itself, however big
    toast.success('Your backup is downloading', { description: 'Keep the passphrase somewhere safe: without it the file can’t be opened.' })
    setPass('')
    setAgain('')
  }
  return (
    <section className="rounded-lg border border-border bg-surface px-5 py-4">
      <div className="flex items-start gap-3">
        <Download className="mt-0.5 size-5 shrink-0 text-muted-foreground" />
        <div className="min-w-0 flex-1 space-y-4">
          <div>
            <h2 className="font-medium">Download a full backup</h2>
            <p className="text-[0.8125rem] text-muted-foreground">
              One encrypted file with everything in the panel: accounts and their passwords, teams, plans, API tokens, settings, sources,
              destinations with stream keys, broadcasts, schedules, Studio overlays, alert channels and Telegram links. Restore it here or on a new server.
              Not included: run history, logs and statistics, remote streaming servers, and IPTV playlist contents.
            </p>
          </div>
          {/* A plain form post: the download streams straight to disk. */}
          <form ref={form} method="post" action="/api/v1/system/backup/export" className="space-y-3" onSubmit={(e) => { e.preventDefault(); void download() }}>
            <input ref={token} type="hidden" name="_token" />
            <input type="hidden" name="media" value={String(media)} />
            <input type="hidden" name="iptv" value={String(iptv)} />
            <div className="grid gap-3 sm:grid-cols-2">
              <div className="space-y-1.5">
                <Label htmlFor="bk-pass">Passphrase</Label>
                <Input id="bk-pass" name="passphrase" type="password" autoComplete="new-password" value={pass} onChange={(e) => setPass(e.target.value)} placeholder="At least 10 characters" />
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="bk-again">Again</Label>
                <Input id="bk-again" type="password" autoComplete="new-password" value={again} onChange={(e) => setAgain(e.target.value)} />
              </div>
            </div>
            <label className="flex items-start gap-2.5 text-sm">
              <Checkbox checked={media} onCheckedChange={(c) => setMedia(!!c)} className="mt-0.5" />
              <span>Include media files <span className="block text-xs text-muted-foreground">Logos, images, videos and fonts. Makes the file bigger.</span></span>
            </label>
            <label className="flex items-start gap-2.5 text-sm">
              <Checkbox checked={iptv} onCheckedChange={(c) => setIptv(!!c)} className="mt-0.5" />
              <span>Include IPTV playlists as their link <span className="block text-xs text-muted-foreground">Playlists added by URL download again after a restore. Uploaded or pasted ones aren't included.</span></span>
            </label>
            <div className="flex flex-wrap items-center gap-3">
              <Button type="submit" disabled={!ok}><FileArchive /> Download backup</Button>
              {pass && again && pass !== again && <span className="text-xs text-status-fail">The passphrases don't match.</span>}
            </div>
          </form>
        </div>
      </div>
    </section>
  )
}

function RestoreCard() {
  const file = useRef<HTMLInputElement>(null)
  const [picked, setPicked] = useState<File | null>(null)
  const [pass, setPass] = useState('')
  const [progress, setProgress] = useState<number | null>(null)
  const [manifest, setManifest] = useState<Manifest | null>(null)
  const [confirm, setConfirm] = useState('')
  const [started, setStarted] = useState(false)

  const check = useMutation({
    mutationFn: async () => {
      let uploadId = ''
      if (picked) {
        setProgress(0)
        uploadId = await uploadChunks(picked, null, setProgress)
        setPicked(null)
      }
      return api.post<Manifest>('system/backup/check', { upload_id: uploadId, passphrase: pass })
    },
    onSuccess: setManifest,
    onError: (e) => toast.error(msg(e)),
    onSettled: () => setProgress(null),
  })
  const restore = useMutation({
    mutationFn: () => api.post<RestoreStatus>('system/backup/restore', { passphrase: pass, confirm }),
    onSuccess: () => setStarted(true),
    onError: (e) => toast.error(msg(e)),
  })
  const status = useQuery({
    queryKey: ['system', 'backup', 'restore'],
    queryFn: async () => {
      const res = await fetch('/api/v1/system/backup/restore', { credentials: 'same-origin' })
      if (res.status === 401) return { restore: { state: 'succeeded', message: 'Restored. Sign in with an account from the backup.' } as RestoreStatus, signedOut: true }
      const body = await res.json()
      return { restore: body.data?.restore as RestoreStatus | null, signedOut: false }
    },
    enabled: started,
    refetchInterval: (q) => (q.state.data?.restore?.state === 'running' || !q.state.data ? 2000 : false),
  })
  const st = status.data?.restore

  return (
    <section className="rounded-lg border border-border bg-surface px-5 py-4">
      <div className="flex items-start gap-3">
        <ArchiveRestore className="mt-0.5 size-5 shrink-0 text-muted-foreground" />
        <div className="min-w-0 flex-1 space-y-4">
          <div>
            <h2 className="font-medium">Restore a backup</h2>
            <p className="text-[0.8125rem] text-muted-foreground">
              Replaces <b className="font-medium text-foreground">everything</b> in this panel with the backup, including the accounts. Stop all broadcasts first.
              A copy of the current database is kept on the server, and everyone signs in again afterwards.
            </p>
          </div>

          {!manifest && (
            <form className="grid gap-3 sm:grid-cols-[1fr_1fr_auto] sm:items-end" onSubmit={(e) => { e.preventDefault(); check.mutate() }}>
              <div className="space-y-1.5">
                <Label htmlFor="rs-file">Backup file (.stbk)</Label>
                <input ref={file} id="rs-file" type="file" accept=".stbk,application/octet-stream" className="block w-full text-sm file:mr-3 file:rounded-md file:border file:border-border file:bg-surface-raised file:px-3 file:py-1.5 file:text-sm"
                  onChange={(e) => setPicked(e.target.files?.[0] ?? null)} />
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="rs-pass">Passphrase</Label>
                <Input id="rs-pass" type="password" autoComplete="off" value={pass} onChange={(e) => setPass(e.target.value)} />
              </div>
              <Button type="submit" disabled={!picked || !pass || check.isPending}>
                {check.isPending && <Loader2 className="animate-spin" />}
                {progress !== null ? `Uploading ${Math.round(progress * 100)}%` : check.isPending ? 'Checking…' : 'Check backup'}
              </Button>
            </form>
          )}

          {manifest && !started && (
            <div className="space-y-3 rounded-md border border-border p-3">
              <p className="text-sm">
                Backup from <b className="font-medium">{new Date(manifest.created_at).toLocaleString()}</b> (Streamly {manifest.version}):
              </p>
              <ul className="grid grid-cols-2 gap-x-6 gap-y-0.5 text-[0.8125rem] text-muted-foreground sm:grid-cols-3">
                {[['users', 'accounts'], ['broadcasts', 'broadcasts'], ['sources', 'sources'], ['destinations', 'destinations'],
                  ['overlay_templates', 'overlays'], ['media_assets', 'media items'], ['broadcast_schedules', 'schedules'],
                  ['notification_channels', 'alert channels'], ['iptv_playlists', 'IPTV playlists']].map(([k, l]) => (
                  <li key={k}><span className="tabular text-foreground">{manifest.counts[k] ?? 0}</span> {l}</li>
                ))}
              </ul>
              {!manifest.options.media && <p className="flex items-center gap-1.5 text-xs text-status-warn"><AlertTriangle className="size-3.5" /> Made without media files: images and videos need uploading again.</p>}
              <div className="flex flex-wrap items-end gap-2">
                <div className="space-y-1.5">
                  <Label htmlFor="rs-confirm">Type RESTORE to replace everything</Label>
                  <Input id="rs-confirm" value={confirm} onChange={(e) => setConfirm(e.target.value)} className="w-48" autoComplete="off" />
                </div>
                <Button variant="destructive" disabled={confirm !== 'RESTORE' || restore.isPending} onClick={() => restore.mutate()}>
                  {restore.isPending && <Loader2 className="animate-spin" />} Restore
                </Button>
                <Button variant="ghost" onClick={() => { setManifest(null); setConfirm(''); if (file.current) file.current.value = '' }}>Cancel</Button>
              </div>
            </div>
          )}

          {started && (
            <div className="flex items-start gap-2 rounded-md border border-border p-3 text-sm">
              {!st || st.state === 'running' ? <Loader2 className="mt-0.5 size-4 animate-spin" />
                : st.state === 'succeeded' ? <CheckCircle2 className="mt-0.5 size-4 text-status-live" /> : <XCircle className="mt-0.5 size-4 text-status-fail" />}
              <div>
                <p>{st?.message ?? 'Restoring…'}</p>
                {st?.state === 'succeeded' && <Button size="sm" className="mt-2" onClick={() => window.location.assign('/login')}>Sign in</Button>}
              </div>
            </div>
          )}
        </div>
      </div>
    </section>
  )
}
