import { ArrowLeft, FileUp, Link2, ListVideo, Loader2, Search, Tv } from 'lucide-react'
import { useMemo, useRef, useState } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Textarea } from '@/components/ui/textarea'
import { ApiError } from '@/lib/api'
import { type M3UChannel, useImportChannels, useReadM3U } from './api'

const MAX_CONTENT = 3 * 1024 * 1024 // matches the server's limit for pasted/uploaded lists
const ROWS = 300 // rows rendered at once; search narrows big lists
const ALL = '__all__'

export function ImportM3UDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const [channels, setChannels] = useState<M3UChannel[] | null>(null)
  const [maxImport, setMaxImport] = useState(200)

  const close = (o: boolean) => {
    onOpenChange(o)
    if (!o) setChannels(null)
  }

  return (
    <Dialog open={open} onOpenChange={close}>
      <DialogContent className="bg-popover sm:max-w-3xl">
        <DialogHeader>
          <DialogTitle>Import channels from a playlist</DialogTitle>
          <DialogDescription>
            Read an IPTV or M3U channel list, choose channels, and Streamly adds each one as a source.
          </DialogDescription>
        </DialogHeader>
        {channels ? (
          <ChannelPicker channels={channels} maxImport={maxImport} onBack={() => setChannels(null)} onDone={() => close(false)} />
        ) : (
          <PlaylistLoader onLoaded={(c, max) => { setChannels(c); setMaxImport(max) }} onCancel={() => close(false)} />
        )}
      </DialogContent>
    </Dialog>
  )
}

function PlaylistLoader({ onLoaded, onCancel }: { onLoaded: (c: M3UChannel[], max: number) => void; onCancel: () => void }) {
  const read = useReadM3U()
  const [tab, setTab] = useState('url')
  const [url, setUrl] = useState('')
  const [text, setText] = useState('')
  const [fileName, setFileName] = useState('')
  const [error, setError] = useState('')
  const fileRef = useRef<HTMLInputElement>(null)

  const submit = (e: React.FormEvent) => {
    e.preventDefault()
    setError('')
    const input = tab === 'url' ? { url: url.trim() } : { content: text }
    if ('url' in input ? !input.url : !input.content.trim()) {
      setError(tab === 'url' ? 'Enter the playlist URL.' : tab === 'file' ? 'Choose a playlist file.' : 'Paste the playlist.')
      return
    }
    read.mutate(input, {
      onSuccess: (r) => onLoaded(r.channels, r.max_import),
      onError: (err) => {
        const fields = err instanceof ApiError ? err.fields : undefined
        setError(fields?.url?.[0] ?? fields?.content?.[0] ?? (err as Error).message)
      },
    })
  }

  const onFile = async (f: File | undefined) => {
    setError('')
    if (!f) return
    if (f.size > MAX_CONTENT) {
      setError('This file is larger than 3 MB. Use the playlist URL instead.')
      return
    }
    setFileName(f.name)
    setText(await f.text())
  }

  return (
    <form onSubmit={submit} className="space-y-4" noValidate>
      <Tabs value={tab} onValueChange={(v) => { setTab(v); setError('') }}>
        <TabsList className="w-full">
          <TabsTrigger value="url" className="flex-1"><Link2 /> Link</TabsTrigger>
          <TabsTrigger value="file" className="flex-1"><FileUp /> File</TabsTrigger>
          <TabsTrigger value="paste" className="flex-1"><ListVideo /> Paste</TabsTrigger>
        </TabsList>
        <TabsContent value="url" className="space-y-1.5 pt-3">
          <Label htmlFor="m3u-url">Playlist URL</Label>
          <Input id="m3u-url" placeholder="https://provider.example.com/get.php?username=…&type=m3u_plus" autoComplete="off" spellCheck={false}
            value={url} onChange={(e) => setUrl(e.target.value)} aria-invalid={!!error} />
          <p className="text-xs text-muted-foreground">The server downloads the list (up to 16 MB). Your provider's M3U link usually ends in .m3u or contains type=m3u.</p>
        </TabsContent>
        <TabsContent value="file" className="space-y-1.5 pt-3">
          <Label htmlFor="m3u-file">Playlist file</Label>
          <input ref={fileRef} id="m3u-file" type="file" accept=".m3u,.m3u8,.txt,audio/x-mpegurl,application/vnd.apple.mpegurl" className="sr-only"
            onChange={(e) => onFile(e.target.files?.[0])} />
          <button type="button" onClick={() => fileRef.current?.click()}
            className="flex w-full flex-col items-center gap-2 rounded-lg border border-dashed border-border-strong px-4 py-8 text-sm text-muted-foreground hover:bg-accent/40">
            <FileUp className="size-5" aria-hidden />
            {fileName ? <span className="text-foreground">{fileName}</span> : <span>Choose an .m3u file (up to 3 MB)</span>}
          </button>
        </TabsContent>
        <TabsContent value="paste" className="space-y-1.5 pt-3">
          <Label htmlFor="m3u-text">Playlist text</Label>
          <Textarea id="m3u-text" rows={8} className="font-mono text-xs" spellCheck={false} value={text} onChange={(e) => setText(e.target.value)}
            placeholder={'#EXTM3U\n#EXTINF:-1 group-title="News",Channel name\nhttps://example.com/live/channel.m3u8'} />
        </TabsContent>
      </Tabs>
      {error && <p role="alert" className="text-sm text-status-fail">{error}</p>}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onCancel}>Cancel</Button>
        <Button type="submit" disabled={read.isPending}>
          {read.isPending && <Loader2 className="animate-spin" />}
          Read playlist
        </Button>
      </DialogFooter>
    </form>
  )
}

function ChannelPicker({ channels, maxImport, onBack, onDone }: { channels: M3UChannel[]; maxImport: number; onBack: () => void; onDone: () => void }) {
  const importer = useImportChannels()
  const [search, setSearch] = useState('')
  const [group, setGroup] = useState(ALL)
  const [chosen, setChosen] = useState<Set<number>>(new Set())

  const groups = useMemo(() => {
    const counts = new Map<string, number>()
    for (const c of channels) if (c.group) counts.set(c.group, (counts.get(c.group) ?? 0) + 1)
    return [...counts.entries()].sort((a, b) => a[0].localeCompare(b[0]))
  }, [channels])

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase()
    const out: number[] = []
    channels.forEach((c, i) => {
      if (group !== ALL && c.group !== group) return
      if (q && !c.name.toLowerCase().includes(q) && !(c.group ?? '').toLowerCase().includes(q)) return
      out.push(i)
    })
    return out
  }, [channels, search, group])

  const shown = filtered.slice(0, ROWS)
  const full = chosen.size >= maxImport
  const allShownChosen = shown.length > 0 && shown.every((i) => chosen.has(i))

  const toggle = (i: number, on: boolean) =>
    setChosen((prev) => {
      const next = new Set(prev)
      if (on && next.size < maxImport) next.add(i)
      else if (!on) next.delete(i)
      return next
    })

  const toggleShown = (on: boolean) =>
    setChosen((prev) => {
      const next = new Set(prev)
      for (const i of shown) {
        if (on && next.size >= maxImport) break
        if (on) next.add(i)
        else next.delete(i)
      }
      return next
    })

  const doImport = () => {
    const list = [...chosen].sort((a, b) => a - b).map((i) => channels[i])
    importer.mutate(list, {
      onSuccess: ({ results }) => {
        const failed = results.filter((r) => r.error)
        const ok = results.length - failed.length
        if (ok > 0) {
          toast.success(`${ok} ${ok === 1 ? 'source' : 'sources'} added`, {
            description: 'Each one is checked with FFprobe, one at a time.',
          })
        }
        if (failed.length > 0) {
          toast.error(`${failed.length} ${failed.length === 1 ? 'channel' : 'channels'} could not be added`, {
            description: failed.slice(0, 4).map((f) => `${f.name}: ${f.error}`).join('\n') + (failed.length > 4 ? `\n…and ${failed.length - 4} more` : ''),
          })
        }
        if (ok > 0) onDone()
      },
      onError: (e) => toast.error((e as Error).message),
    })
  }

  return (
    <div className="space-y-3">
      <div className="flex flex-col gap-2 sm:flex-row">
        <div className="relative flex-1">
          <Search className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" aria-hidden />
          <Input aria-label="Search channels" placeholder={`Search ${channels.length.toLocaleString()} channels`} className="pl-8"
            value={search} onChange={(e) => setSearch(e.target.value)} autoFocus />
        </div>
        {groups.length > 0 && (
          <Select value={group} onValueChange={setGroup}>
            <SelectTrigger aria-label="Group" className="sm:w-56"><SelectValue /></SelectTrigger>
            <SelectContent>
              <SelectItem value={ALL}>All groups ({channels.length.toLocaleString()})</SelectItem>
              {groups.map(([g, n]) => <SelectItem key={g} value={g}>{g} ({n})</SelectItem>)}
            </SelectContent>
          </Select>
        )}
      </div>

      <div className="overflow-hidden rounded-lg border border-border">
        <label className="flex items-center gap-3 border-b border-border bg-muted/40 px-3 py-2 text-xs text-muted-foreground">
          <Checkbox checked={allShownChosen} onCheckedChange={(c) => toggleShown(c === true)} aria-label="Select all shown channels" />
          <span className="flex-1">
            {filtered.length === 0 ? 'No channels match' : filtered.length > ROWS
              ? `Showing ${ROWS} of ${filtered.length.toLocaleString()} matches. Search to narrow the list.`
              : `${filtered.length.toLocaleString()} ${filtered.length === 1 ? 'channel' : 'channels'}`}
          </span>
        </label>
        <ul className="max-h-[22rem] divide-y divide-border overflow-y-auto">
          {shown.map((i) => {
            const c = channels[i]
            const on = chosen.has(i)
            return (
              <li key={i}>
                <label className="flex cursor-pointer items-center gap-3 px-3 py-2 hover:bg-accent/40">
                  <Checkbox checked={on} disabled={!on && full} onCheckedChange={(v) => toggle(i, v === true)} aria-label={`Select ${c.name}`} />
                  <ChannelLogo src={c.logo} />
                  <span className="min-w-0 flex-1">
                    <span className="block truncate text-sm font-medium">{c.name}</span>
                    <span className="block truncate text-xs text-muted-foreground">
                      {[c.group, hostOf(c.url), c.user_agent && 'custom User-Agent'].filter(Boolean).join(' · ')}
                    </span>
                  </span>
                </label>
              </li>
            )
          })}
        </ul>
      </div>

      <DialogFooter className="items-center sm:justify-between">
        <p className="text-sm text-muted-foreground" aria-live="polite">
          {chosen.size} selected{full ? ` (the most one import can add is ${maxImport})` : ''}
        </p>
        <div className="flex gap-2">
          <Button variant="outline" onClick={onBack}><ArrowLeft /> Back</Button>
          <Button onClick={doImport} disabled={chosen.size === 0 || importer.isPending}>
            {importer.isPending && <Loader2 className="animate-spin" />}
            Add {chosen.size || ''} {chosen.size === 1 ? 'source' : 'sources'}
          </Button>
        </div>
      </DialogFooter>
    </div>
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
  return (
    <img src={src} alt="" loading="lazy" referrerPolicy="no-referrer" onError={() => setBroken(true)}
      className="size-8 shrink-0 rounded-md border border-border bg-muted object-contain p-0.5" />
  )
}

function hostOf(url: string) {
  try {
    return new URL(url).host
  } catch {
    return ''
  }
}
