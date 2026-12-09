import { AlertTriangle, ChevronLeft, ChevronRight, Copy, FileUp, Play, Link2, ListVideo, Loader2, Plus, RefreshCw, Search, Trash2, Tv } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { toast } from 'sonner'
import { ConfirmDialog } from '@/components/ConfirmDialog'
import { EmptyState } from '@/components/EmptyState'
import { PlayerDialog } from '@/components/LivePlayer'
import { Page, PageHeader } from '@/components/PageHeader'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Skeleton } from '@/components/ui/skeleton'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Textarea } from '@/components/ui/textarea'
import { useCan } from '@/features/auth/api'
import { uploadChunks } from '@/features/media/upload'
import type { ChannelImportResult } from '@/features/sources/api'
import { api, ApiError } from '@/lib/api'
import { copyText } from '@/lib/browser'
import { formatBytes, timeAgo } from '@/lib/format'
import { cn } from '@/lib/utils'
import { type ChannelKind, type IPTVPlaylist, type PlaylistChannel, useAddPlaylist, useChannels, usePlaylist, usePlaylistActions, usePlaylists } from './api'

const MAX_IMPORT = 200
const PER_PAGE = 100
const KIND_LABEL: Record<ChannelKind, string> = { live: 'Live TV', movie: 'Movies', series: 'Series' }

export function PlaylistsPage() {
  const { data, isPending } = usePlaylists()
  const canManage = useCan('sources.manage')
  const [adding, setAdding] = useState(false)
  const [picked, setPicked] = useState<string | null>(null)
  const selected = data?.find((p) => p.id === picked) ?? data?.[0] ?? null

  return (
    <>
      <PageHeader
        title="IPTV playlists"
        description="Save your provider's M3U list on the server, browse it by group, and add the channels you want as sources. Lists of any size work, films and series included."
        actions={canManage && <Button onClick={() => setAdding(true)}><Plus /> Add playlist</Button>}
      />
      <Page>
        {isPending ? (
          <Skeleton className="h-[60vh] w-full" />
        ) : !data?.length ? (
          <EmptyState icon={ListVideo} title="No playlists yet" description="Add your provider's M3U link (or upload the file). The server downloads it, even hundreds of megabytes, and sorts the channels by group.">
            {canManage && <Button size="sm" onClick={() => setAdding(true)}><Plus /> Add playlist</Button>}
          </EmptyState>
        ) : (
          <div className="grid gap-4 lg:grid-cols-[16rem_minmax(0,1fr)]">
            <nav aria-label="Playlists" className="space-y-1">
              {data.map((p) => (
                <button key={p.id} type="button" onClick={() => setPicked(p.id)} aria-current={selected?.id === p.id}
                  className={cn('w-full rounded-lg border px-3 py-2.5 text-left transition-colors',
                    selected?.id === p.id ? 'border-brand/50 bg-brand/10' : 'border-border bg-surface hover:bg-accent/40')}>
                  <span className="block truncate text-sm font-medium">{p.name}</span>
                  <span className="mt-0.5 flex items-center gap-1.5 text-xs text-muted-foreground">
                    <StatusLine p={p} />
                  </span>
                </button>
              ))}
            </nav>
            {selected && <PlaylistView key={selected.id} playlist={selected} canManage={canManage} onDeleted={() => setPicked(null)} />}
          </div>
        )}
      </Page>
      <AddPlaylistDialog open={adding} onOpenChange={setAdding} onAdded={(id) => setPicked(id)} />
    </>
  )
}

function StatusLine({ p }: { p: IPTVPlaylist }) {
  switch (p.status) {
    case 'pending':
      return <><Loader2 className="size-3 animate-spin" /> Waiting…</>
    case 'downloading':
      return <><Loader2 className="size-3 animate-spin text-brand" /> {formatBytes(p.bytes)}{p.channel_count ? ` · ${p.channel_count.toLocaleString()} entries` : ''}</>
    case 'failed':
      return <span className="flex items-center gap-1 text-status-fail"><AlertTriangle className="size-3" /> Failed</span>
    default:
      return <>{p.channel_count.toLocaleString()} entries · {p.group_count.toLocaleString()} groups</>
  }
}

function PlaylistView({ playlist: p, canManage, onDeleted }: { playlist: IPTVPlaylist; canManage: boolean; onDeleted: () => void }) {
  const { refresh, remove } = usePlaylistActions()
  const hasData = p.status === 'ready' || (p.refreshed_at && p.status !== 'failed')

  return (
    <section className="min-w-0 space-y-4">
      <div className="flex flex-wrap items-start gap-3 rounded-lg border border-border bg-surface px-4 py-3">
        <div className="min-w-0 flex-1">
          <h2 className="truncate text-base font-semibold">{p.name}</h2>
          <p className="truncate text-xs text-muted-foreground">
            {[p.url || (p.origin === 'upload' ? 'Uploaded file' : 'Pasted text'), p.bytes ? formatBytes(p.bytes) : '', p.refreshed_at ? `updated ${timeAgo(p.refreshed_at)}` : '']
              .filter(Boolean).join(' · ')}
          </p>
        </div>
        {canManage && (
          <div className="flex items-center gap-1">
            {p.origin === 'url' && (
              <Button size="sm" variant="outline" disabled={p.status === 'downloading' || p.status === 'pending' || refresh.isPending}
                onClick={() => refresh.mutate(p.id, { onError: (e) => toast.error(e.message) })}>
                <RefreshCw className={cn((p.status === 'downloading' || refresh.isPending) && 'animate-spin')} /> Refresh
              </Button>
            )}
            <ConfirmDialog
              trigger={<Button variant="ghost" size="icon-sm" aria-label="Delete playlist" title="Delete playlist"><Trash2 /></Button>}
              title={`Delete ${p.name}?`}
              description="The saved list is removed from the server. Sources you already added from it stay."
              confirmLabel="Delete playlist" destructive
              onConfirm={() => remove.mutate(p.id, { onSuccess: () => { toast.success('Playlist deleted'); onDeleted() }, onError: (e) => toast.error(e.message) })} />
          </div>
        )}
      </div>

      {(p.status === 'downloading' || p.status === 'pending') && <Progress p={p} />}
      {p.status === 'failed' && (
        <div role="alert" className="rounded-lg border border-status-fail/40 bg-status-fail/10 px-4 py-3 text-sm">
          <p className="font-medium text-status-fail">The playlist could not be read.</p>
          <p className="mt-1 text-muted-foreground">{p.error}</p>
        </div>
      )}
      {hasData && <Browser playlist={p} canManage={canManage} />}

    </section>
  )
}

function Progress({ p }: { p: IPTVPlaylist }) {
  const pct = p.total_bytes > 0 ? Math.min(100, (p.bytes / p.total_bytes) * 100) : null
  return (
    <div className="rounded-lg border border-border bg-surface px-4 py-3 text-sm">
      <p className="flex items-center gap-2 font-medium"><Loader2 className="size-4 animate-spin text-brand" />
        {p.status === 'pending' ? 'Waiting to start…' : 'Downloading and sorting the playlist…'}
      </p>
      <div className="mt-3 h-1.5 overflow-hidden rounded-full bg-muted" role="progressbar" aria-valuemin={0} aria-valuemax={100} aria-valuenow={pct ?? undefined}>
        <div className={cn('h-full rounded-full bg-brand transition-[width]', pct === null && 'w-1/3 animate-pulse')} style={pct !== null ? { width: `${pct}%` } : undefined} />
      </div>
      <p className="mt-2 text-xs text-muted-foreground">
        {formatBytes(p.bytes)}{p.total_bytes ? ` of ${formatBytes(p.total_bytes)}` : ''} · {p.channel_count.toLocaleString()} entries read.
        {' '}You can leave this page; it keeps going on the server.
      </p>
    </div>
  )
}

function useDebounced<T>(value: T, ms: number) {
  const [v, setV] = useState(value)
  useEffect(() => {
    const t = setTimeout(() => setV(value), ms)
    return () => clearTimeout(t)
  }, [value, ms])
  return v
}

function Browser({ playlist: p, canManage }: { playlist: IPTVPlaylist; canManage: boolean }) {
  const [kind, setKind] = useState<ChannelKind | ''>('')
  const [group, setGroup] = useState('')
  const [groupFilter, setGroupFilter] = useState('')
  const [search, setSearch] = useState('')
  const [page, setPage] = useState(1)
  const [chosen, setChosen] = useState<Map<number, string>>(new Map())
  const q = useDebounced(search.trim(), 300)
  const info = usePlaylist(p.id, kind)
  // refetch groups when a refresh finishes
  const { refetch } = info
  useEffect(() => { if (p.status === 'ready') refetch() }, [p.status, p.refreshed_at, refetch])
  const channels = useChannels(p.id, { group, kind, search: q, page, perPage: PER_PAGE }, true)
  const { importChannels } = usePlaylistActions()

  useEffect(() => setPage(1), [group, kind, q])

  const groups = info.data?.groups ?? []
  const kinds = info.data?.kinds
  const shownGroups = useMemo(() => {
    const f = groupFilter.trim().toLowerCase()
    return (f ? groups.filter((g) => g.name.toLowerCase().includes(f)) : groups).slice(0, 1000)
  }, [groups, groupFilter])
  const groupCount = groups.find((g) => g.name === group)?.count ?? 0
  const rows = channels.data?.data ?? []
  const meta = channels.data?.meta
  const full = chosen.size >= MAX_IMPORT
  const allOnPage = rows.length > 0 && rows.every((r) => chosen.has(r.index))

  const toggle = (index: number, name: string, on: boolean) =>
    setChosen((prev) => {
      const next = new Map(prev)
      if (on && next.size < MAX_IMPORT) next.set(index, name)
      else if (!on) next.delete(index)
      return next
    })
  const togglePage = (on: boolean) =>
    setChosen((prev) => {
      const next = new Map(prev)
      for (const r of rows) {
        if (on && next.size >= MAX_IMPORT) break
        if (on) next.set(r.index, r.name)
        else next.delete(r.index)
      }
      return next
    })

  const report = ({ results }: { results: ChannelImportResult[] }) => {
    const failed = results.filter((r) => r.error)
    const ok = results.length - failed.length
    if (ok) toast.success(`${ok} ${ok === 1 ? 'source' : 'sources'} added`, { description: 'Each one is checked with FFprobe, one at a time.' })
    if (failed.length) {
      toast.error(`${failed.length} could not be added`, {
        description: failed.slice(0, 4).map((f) => `${f.name}: ${f.error}`).join('\n') + (failed.length > 4 ? `\n…and ${failed.length - 4} more` : ''),
      })
    }
    if (ok) setChosen(new Map())
  }
  const addChosen = () => importChannels.mutate({ id: p.id, indexes: [...chosen.keys()].sort((a, b) => a - b) }, { onSuccess: report, onError: (e) => toast.error(e.message) })
  const addGroup = () => importChannels.mutate({ id: p.id, group }, { onSuccess: report, onError: (e) => toast.error(e.message) })

  const kindTabs = (['live', 'movie', 'series'] as const).filter((k) => (kinds?.[k] ?? 0) > 0)
  const [playing, setPlaying] = useState<PlaylistChannel | null>(null)
  const copyLink = async (c: PlaylistChannel) => {
    try {
      const r = await api.get<{ url: string }>(`iptv-playlists/${p.id}/channels/${c.index}/url`)
      await copyText(r.url)
      toast.success('Link copied', { description: c.name })
    } catch (e) {
      toast.error((e as Error).message || 'Could not copy the link')
    }
  }

  return (
    <div className="space-y-3">
      {kindTabs.length > 1 && (
        <div role="tablist" aria-label="Type" className="inline-flex gap-1 rounded-lg border border-border bg-surface p-1">
          {([''] as (ChannelKind | '')[]).concat(kindTabs).map((k) => (
            <button key={k || 'all'} type="button" role="tab" aria-selected={kind === k} onClick={() => { setKind(k); setGroup('') }}
              className={cn('rounded-md px-3 py-1 text-xs font-medium transition-colors', kind === k ? 'bg-surface-raised text-foreground shadow-xs' : 'text-muted-foreground hover:text-foreground')}>
              {k ? KIND_LABEL[k] : 'All'} <span className="tabular text-muted-foreground">{(k ? kinds![k] : p.channel_count).toLocaleString()}</span>
            </button>
          ))}
        </div>
      )}

      <div className="grid gap-3 md:grid-cols-[15rem_minmax(0,1fr)]">
        <div className="flex max-h-[34rem] flex-col overflow-hidden rounded-lg border border-border bg-surface">
          <div className="border-b border-border p-2">
            <Input value={groupFilter} onChange={(e) => setGroupFilter(e.target.value)} placeholder={`Filter ${groups.length.toLocaleString()} groups`} aria-label="Filter groups" className="h-8 text-xs" />
          </div>
          <ul className="min-h-0 flex-1 overflow-y-auto p-1 text-sm" aria-label="Groups">
            <li>
              <GroupButton active={group === ''} name="All groups" count={kind ? kinds?.[kind] ?? 0 : p.channel_count} onClick={() => setGroup('')} />
            </li>
            {shownGroups.map((g) => (
              <li key={g.name}><GroupButton active={group === g.name} name={g.name || 'No group'} count={g.count} onClick={() => setGroup(g.name)} /></li>
            ))}
            {info.isPending && <li className="px-2 py-1.5 text-xs text-muted-foreground">Loading groups…</li>}
            {groups.length > shownGroups.length && !groupFilter && <li className="px-2 py-1.5 text-xs text-muted-foreground">Filter to see the other {(groups.length - shownGroups.length).toLocaleString()} groups.</li>}
          </ul>
        </div>

        <div className="min-w-0 overflow-hidden rounded-lg border border-border bg-surface">
          <div className="flex flex-wrap items-center gap-2 border-b border-border p-2">
            <div className="relative min-w-48 flex-1">
              <Search className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" aria-hidden />
              <Input value={search} onChange={(e) => setSearch(e.target.value)} placeholder={group ? `Search in ${group}` : 'Search channels'} aria-label="Search channels" className="h-8 pl-8 text-sm" />
            </div>
            {canManage && group && groupCount > 0 && groupCount <= MAX_IMPORT && (
              <Button size="sm" variant="outline" disabled={importChannels.isPending} onClick={addGroup}>Add whole group ({groupCount})</Button>
            )}
          </div>
          <label className="flex items-center gap-3 border-b border-border bg-muted/40 px-3 py-1.5 text-xs text-muted-foreground">
            {canManage && <Checkbox checked={allOnPage} onCheckedChange={(c) => togglePage(c === true)} aria-label="Select this page" />}
            <span className="flex-1" aria-live="polite">
              {channels.isPending ? 'Loading…' : meta ? `${meta.total.toLocaleString()} ${meta.total === 1 ? 'entry' : 'entries'}` : ''}
              {channels.isFetching && !channels.isPending && <Loader2 className="ml-2 inline size-3 animate-spin" />}
            </span>
            {meta && meta.pages > 1 && (
              <span className="flex items-center gap-1">
                <Button variant="ghost" size="icon-sm" className="size-6" aria-label="Previous page" disabled={page <= 1} onClick={(e) => { e.preventDefault(); setPage(page - 1) }}><ChevronLeft /></Button>
                <span className="tabular">{page.toLocaleString()} / {meta.pages.toLocaleString()}</span>
                <Button variant="ghost" size="icon-sm" className="size-6" aria-label="Next page" disabled={page >= meta.pages} onClick={(e) => { e.preventDefault(); setPage(page + 1) }}><ChevronRight /></Button>
              </span>
            )}
          </label>
          {channels.isError ? (
            <p className="p-4 text-sm text-status-fail">{(channels.error as Error).message}</p>
          ) : (
            <ul className={cn('max-h-[30rem] divide-y divide-border overflow-y-auto', channels.isFetching && 'opacity-70')}>
              {rows.map((c) => {
                const on = chosen.has(c.index)
                return (
                  <li key={c.index}>
                    <div className={cn('group flex items-center gap-3 px-3 py-2', canManage && 'hover:bg-accent/40')}>
                      <label className="flex min-w-0 flex-1 cursor-pointer items-center gap-3">
                        {canManage && <Checkbox checked={on} disabled={!on && full} onCheckedChange={(v) => toggle(c.index, c.name, v === true)} aria-label={`Select ${c.name}`} />}
                        <ChannelLogo src={c.logo} />
                        <span className="min-w-0 flex-1">
                          <span className="block truncate text-sm font-medium">{c.name}</span>
                          <span className="block truncate text-xs text-muted-foreground">{[c.group, c.kind !== 'live' && KIND_LABEL[c.kind], hostOf(c.display_url)].filter(Boolean).join(' · ')}</span>
                        </span>
                      </label>
                      <Button variant="ghost" size="icon-sm" aria-label={`Play ${c.name}`} title="Play" onClick={() => setPlaying(c)}><Play /></Button>
                      {canManage && <Button variant="ghost" size="icon-sm" aria-label={`Copy the link of ${c.name}`} title="Copy link" onClick={() => copyLink(c)}><Copy /></Button>}
                    </div>
                  </li>
                )
              })}
              {!channels.isPending && rows.length === 0 && <li className="p-6 text-center text-sm text-muted-foreground">Nothing matches.</li>}
            </ul>
          )}
        </div>
      </div>

      <PlayerDialog title={playing?.name ?? ''} src={playing ? `/api/v1/iptv-playlists/${p.id}/channels/${playing.index}/preview/index.m3u8` : null} onClose={() => setPlaying(null)}>
        {playing && canManage && (
          <div className="flex flex-wrap gap-2">
            <Button size="sm" variant="outline" onClick={() => copyLink(playing)}><Copy /> Copy link</Button>
            <Button size="sm" disabled={importChannels.isPending}
              onClick={() => importChannels.mutate({ id: p.id, indexes: [playing.index] }, { onSuccess: report, onError: (e) => toast.error(e.message) })}>
              <Plus /> Add as source
            </Button>
          </div>
        )}
      </PlayerDialog>

      {canManage && chosen.size > 0 && (
        <div className="sticky bottom-3 z-10 flex flex-wrap items-center gap-3 rounded-lg border border-border bg-popover px-4 py-2.5 shadow-lg">
          <p className="flex-1 text-sm">
            <span className="font-medium">{chosen.size}</span> selected{full ? ` (the most one import can add is ${MAX_IMPORT})` : ''}
          </p>
          <Button variant="ghost" size="sm" onClick={() => setChosen(new Map())}>Clear</Button>
          <Button size="sm" disabled={importChannels.isPending} onClick={addChosen}>
            {importChannels.isPending && <Loader2 className="animate-spin" />} Add {chosen.size} as {chosen.size === 1 ? 'source' : 'sources'}
          </Button>
        </div>
      )}
    </div>
  )
}

function GroupButton({ active, name, count, onClick }: { active: boolean; name: string; count: number; onClick: () => void }) {
  return (
    <button type="button" onClick={onClick} aria-current={active}
      className={cn('flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-xs', active ? 'bg-accent font-medium text-foreground' : 'text-muted-foreground hover:bg-accent/50 hover:text-foreground')}>
      <span className="min-w-0 flex-1 truncate">{name}</span>
      <span className="tabular shrink-0 text-2xs text-subtle-foreground">{count.toLocaleString()}</span>
    </button>
  )
}

function ChannelLogo({ src }: { src?: string }) {
  const [broken, setBroken] = useState(false)
  if (!src || broken) {
    return (
      <span className="flex size-8 shrink-0 items-center justify-center rounded-md border border-border bg-muted text-muted-foreground">
        <Tv className="size-4" aria-hidden />
      </span>
    )
  }
  return <img src={src} alt="" loading="lazy" referrerPolicy="no-referrer" onError={() => setBroken(true)} className="size-8 shrink-0 rounded-md border border-border bg-muted object-contain p-0.5" />
}

function hostOf(url: string) {
  try {
    return new URL(url).host
  } catch {
    return ''
  }
}

export function AddPlaylistDialog({ open, onOpenChange, onAdded }: { open: boolean; onOpenChange: (o: boolean) => void; onAdded?: (id: string) => void }) {
  const add = useAddPlaylist()
  const [tab, setTab] = useState('url')
  const [name, setName] = useState('')
  const [url, setUrl] = useState('')
  const [ua, setUa] = useState('')
  const [text, setText] = useState('')
  const [file, setFile] = useState<File | null>(null)
  const [progress, setProgress] = useState<number | null>(null)
  const [error, setError] = useState('')
  const fileRef = useRef<HTMLInputElement>(null)
  const abort = useRef<AbortController | null>(null)

  const reset = () => { setName(''); setUrl(''); setUa(''); setText(''); setFile(null); setProgress(null); setError('') }
  const close = (o: boolean) => {
    if (!o) { abort.current?.abort(); reset() }
    onOpenChange(o)
  }

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    setError('')
    let body: Parameters<typeof add.mutate>[0]
    try {
      if (tab === 'url') {
        if (!url.trim()) return setError('Enter the playlist URL.')
        body = { name, url: url.trim(), user_agent: ua.trim() }
      } else if (tab === 'file') {
        if (!file) return setError('Choose a playlist file.')
        abort.current = new AbortController()
        setProgress(0)
        const uploadId = await uploadChunks(file, null, setProgress, abort.current.signal)
        body = { name, upload_id: uploadId, user_agent: ua.trim() }
      } else {
        if (!text.trim()) return setError('Paste the playlist.')
        body = { name, content: text, user_agent: ua.trim() }
      }
    } catch (err) {
      setProgress(null)
      if ((err as Error).name !== 'AbortError') setError((err as Error).message || 'Upload failed')
      return
    }
    add.mutate(body, {
      onSuccess: (p) => {
        toast.success('Playlist added', { description: 'The server is downloading and sorting it now.' })
        onAdded?.(p.id)
        close(false)
      },
      onError: (err) => {
        setProgress(null)
        const f = err instanceof ApiError ? err.fields : undefined
        setError(f?.url?.[0] ?? f?.content?.[0] ?? f?.upload_id?.[0] ?? f?.name?.[0] ?? f?.user_agent?.[0] ?? err.message)
      },
    })
  }

  const busy = add.isPending || progress !== null
  return (
    <Dialog open={open} onOpenChange={close}>
      <DialogContent className="bg-popover sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>Add an IPTV playlist</DialogTitle>
          <DialogDescription>The server downloads the list and keeps it, so you can browse it by group and add channels any time.</DialogDescription>
        </DialogHeader>
        <form onSubmit={submit} className="space-y-4" noValidate>
          <Tabs value={tab} onValueChange={(v) => { setTab(v); setError('') }}>
            <TabsList className="w-full">
              <TabsTrigger value="url" className="flex-1"><Link2 /> Link</TabsTrigger>
              <TabsTrigger value="file" className="flex-1"><FileUp /> File</TabsTrigger>
              <TabsTrigger value="paste" className="flex-1"><ListVideo /> Paste</TabsTrigger>
            </TabsList>
            <TabsContent value="url" className="space-y-1.5 pt-3">
              <Label htmlFor="pl-url">Playlist URL</Label>
              <Input id="pl-url" placeholder="https://provider.example.com/get.php?username=…&type=m3u_plus" autoComplete="off" spellCheck={false}
                value={url} onChange={(e) => setUrl(e.target.value)} aria-invalid={!!error} />
              <p className="text-xs text-muted-foreground">Any size: big lists with films and series (hundreds of MB) download in the background.</p>
            </TabsContent>
            <TabsContent value="file" className="space-y-1.5 pt-3">
              <Label htmlFor="pl-file">Playlist file</Label>
              <input ref={fileRef} id="pl-file" type="file" accept=".m3u,.m3u8,.txt,audio/x-mpegurl,application/vnd.apple.mpegurl" className="sr-only"
                onChange={(e) => { setFile(e.target.files?.[0] ?? null); setError('') }} />
              <button type="button" onClick={() => fileRef.current?.click()} disabled={busy}
                className="flex w-full flex-col items-center gap-2 rounded-lg border border-dashed border-border-strong px-4 py-8 text-sm text-muted-foreground hover:bg-accent/40">
                <FileUp className="size-5" aria-hidden />
                {file ? <span className="text-foreground">{file.name} · {formatBytes(file.size)}</span> : <span>Choose an .m3u file</span>}
              </button>
              {progress !== null && (
                <div className="h-1.5 overflow-hidden rounded-full bg-muted" role="progressbar" aria-label="Upload progress" aria-valuenow={Math.round(progress * 100)}>
                  <div className="h-full bg-brand transition-[width]" style={{ width: `${progress * 100}%` }} />
                </div>
              )}
            </TabsContent>
            <TabsContent value="paste" className="space-y-1.5 pt-3">
              <Label htmlFor="pl-text">Playlist text</Label>
              <Textarea id="pl-text" rows={7} className="font-mono text-xs" spellCheck={false} value={text} onChange={(e) => setText(e.target.value)}
                placeholder={'#EXTM3U\n#EXTINF:-1 group-title="News",Channel name\nhttps://example.com/live/channel.m3u8'} />
            </TabsContent>
          </Tabs>
          <div className="grid gap-3 sm:grid-cols-2">
            <div className="space-y-1.5">
              <Label htmlFor="pl-name">Name <span className="text-muted-foreground">(optional)</span></Label>
              <Input id="pl-name" value={name} onChange={(e) => setName(e.target.value)} placeholder="My provider" maxLength={120} />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="pl-ua">User-Agent <span className="text-muted-foreground">(optional)</span></Label>
              <Input id="pl-ua" value={ua} onChange={(e) => setUa(e.target.value)} placeholder="VLC/3.0.20 LibVLC/3.0.20" spellCheck={false} />
            </div>
          </div>
          {error && <p role="alert" className="text-sm text-status-fail">{error}</p>}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => close(false)}>Cancel</Button>
            <Button type="submit" disabled={busy}>
              {busy && <Loader2 className="animate-spin" />}
              {progress !== null && !add.isPending ? `Uploading ${Math.round(progress * 100)}%` : 'Add playlist'}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
