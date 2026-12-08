import { zodResolver } from '@hookform/resolvers/zod'
import { Loader2 } from 'lucide-react'
import { useEffect } from 'react'
import { Controller, useForm } from 'react-hook-form'
import { toast } from 'sonner'
import { applyServerErrors, FieldError } from '@/components/FieldError'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'
import { ApiError } from '@/lib/api'
import type { Source } from '@/types/api'
import { useMedia } from '@/features/media/api'
import { useSaveSource } from './api'
import { sourceSchema, type SourceFormValues } from './schemas'

const TYPES = [
  { value: 'hls', label: 'HLS / HTTP', hint: 'An .m3u8 playlist, or an HTTP stream such as an IPTV channel.', placeholder: 'https://example.com/live/playlist.m3u8' },
  { value: 'rtmp', label: 'RTMP', hint: 'Pull from an RTMP server.', placeholder: 'rtmp://example.com/live/stream' },
  { value: 'srt', label: 'SRT', hint: 'Pull from an SRT listener.', placeholder: 'srt://example.com:9000' },
  { value: 'file', label: 'File', hint: 'A video file in the media folder.', placeholder: 'videos/intro.mp4' },
  { value: 'playlist', label: 'Playlist', hint: 'Videos from the media library, played in order.', placeholder: '' },
] as const

function defaults(source?: Source): SourceFormValues {
  return {
    name: source?.name ?? '',
    type: source?.type ?? 'hls',
    url: '',
    file_path: source?.file_path ?? '',
    asset_ids: source?.asset_ids ?? [],
    timeout_seconds: source?.options.timeout_seconds ?? 15,
    reconnect: source?.options.reconnect ?? true,
    loop: source?.options.loop ?? false,
    user_agent: source?.options.user_agent ?? '',
    referer: source?.options.referer ?? '',
  }
}

export function SourceDialog({ open, onOpenChange, source }: { open: boolean; onOpenChange: (o: boolean) => void; source?: Source }) {
  const save = useSaveSource(source?.id)
  const form = useForm<SourceFormValues>({ resolver: zodResolver(sourceSchema), defaultValues: defaults(source) })
  const type = form.watch('type')
  const meta = TYPES.find((t) => t.value === type)!
  const { errors } = form.formState

  useEffect(() => {
    if (open) form.reset(defaults(source))
  }, [open, source, form])

  const onSubmit = form.handleSubmit((values) => {
    if (!source && values.type !== 'file' && !values.url) {
      form.setError('url', { message: 'Enter the source URL.' })
      return
    }
    save.mutate(values, {
      onSuccess: (saved) => {
        toast.success(source ? 'Source saved' : 'Source added', { description: `Checking ${saved.name} with FFprobe…` })
        onOpenChange(false)
      },
      onError: (err) => {
        if (err instanceof ApiError && applyServerErrors(err.fields, form.setError as never)) return
        toast.error(err instanceof Error ? err.message : 'Could not save the source.')
      },
    })
  })

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="bg-popover sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>{source ? 'Edit source' : 'Add a source'}</DialogTitle>
          <DialogDescription>Streamly checks the source with FFprobe after you save it.</DialogDescription>
        </DialogHeader>
        <form id="source-form" onSubmit={onSubmit} noValidate className="space-y-5">
          <div className="space-y-1.5">
            <Label htmlFor="source-name">Name</Label>
            <Input id="source-name" placeholder="Main studio feed" aria-invalid={!!errors.name} {...form.register('name')} />
            <FieldError message={errors.name?.message} />
          </div>

          <div className="space-y-1.5">
            <Label id="source-type-label">Type</Label>
            <Controller
              control={form.control}
              name="type"
              render={({ field }) => (
                <ToggleGroup aria-labelledby="source-type-label" type="single" variant="outline" value={field.value} onValueChange={(v) => v && field.onChange(v)} className="w-full">
                  {TYPES.map((t) => (
                    <ToggleGroupItem key={t.value} value={t.value} className="flex-1 data-[state=on]:bg-brand-soft data-[state=on]:text-foreground">
                      {t.label}
                    </ToggleGroupItem>
                  ))}
                </ToggleGroup>
              )}
            />
            <p className="text-xs text-muted-foreground">{meta.hint}</p>
          </div>

          {type === 'playlist' ? (
            <Controller control={form.control} name="asset_ids" render={({ field }) => <PlaylistPicker value={field.value} onChange={field.onChange} error={errors.asset_ids?.message} />} />
          ) : type === 'file' ? (
            <div className="space-y-1.5">
              <Label htmlFor="source-path">File path</Label>
              <Input id="source-path" placeholder={meta.placeholder} aria-invalid={!!errors.file_path} {...form.register('file_path')} />
              <p className="text-xs text-muted-foreground">Relative to the media folder on the server. Uploads arrive with the media library.</p>
              <FieldError message={errors.file_path?.message} />
            </div>
          ) : (
            <div className="space-y-1.5">
              <Label htmlFor="source-url">URL</Label>
              <Input
                id="source-url"
                placeholder={source ? 'Leave empty to keep the current URL' : meta.placeholder}
                autoComplete="off"
                spellCheck={false}
                aria-invalid={!!errors.url}
                {...form.register('url')}
              />
              {source?.url && <p className="truncate text-xs text-muted-foreground">Current: {source.url}</p>}
              <FieldError message={errors.url?.message} />
            </div>
          )}

          {type === 'hls' && (
            <details className="group rounded-md border border-border px-3 py-2" open={!!(source?.options.user_agent || source?.options.referer)}>
              <summary className="cursor-pointer text-sm font-medium text-muted-foreground select-none group-open:text-foreground">
                HTTP headers <span className="font-normal">(optional, for IPTV servers that require them)</span>
              </summary>
              <div className="mt-3 space-y-3">
                <div className="space-y-1.5">
                  <Label htmlFor="source-ua">User-Agent</Label>
                  <Input id="source-ua" placeholder="VLC/3.0.20 LibVLC/3.0.20" autoComplete="off" spellCheck={false} aria-invalid={!!errors.user_agent} {...form.register('user_agent')} />
                  <FieldError message={errors.user_agent?.message} />
                </div>
                <div className="space-y-1.5">
                  <Label htmlFor="source-referer">Referer</Label>
                  <Input id="source-referer" placeholder="https://example.com/" autoComplete="off" spellCheck={false} aria-invalid={!!errors.referer} {...form.register('referer')} />
                  <FieldError message={errors.referer?.message} />
                </div>
              </div>
            </details>
          )}

          <div className="grid grid-cols-2 gap-4">
            <div className="space-y-1.5">
              <Label htmlFor="source-timeout">Timeout (seconds)</Label>
              <Input id="source-timeout" type="number" min={3} max={120} className="tabular" {...form.register('timeout_seconds')} />
              <FieldError message={errors.timeout_seconds?.message} />
            </div>
            <div className="space-y-3 pt-6">
              {type === 'playlist' ? (
            <Controller control={form.control} name="asset_ids" render={({ field }) => <PlaylistPicker value={field.value} onChange={field.onChange} error={errors.asset_ids?.message} />} />
          ) : type === 'file' ? (
                <ToggleRow form={form} name="loop" label="Loop the file" />
              ) : (
                <ToggleRow form={form} name="reconnect" label="Reconnect on drops" />
              )}
            </div>
          </div>
        </form>
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            Cancel
          </Button>
          <Button type="submit" form="source-form" disabled={save.isPending}>
            {save.isPending && <Loader2 className="animate-spin" />}
            {source ? 'Save source' : 'Add source'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

function ToggleRow({ form, name, label }: { form: ReturnType<typeof useForm<SourceFormValues>>; name: 'loop' | 'reconnect'; label: string }) {
  return (
    <Controller
      control={form.control}
      name={name}
      render={({ field }) => (
        <label className="flex items-center gap-2.5 text-sm">
          <Switch checked={field.value} onCheckedChange={field.onChange} />
          {label}
        </label>
      )}
    />
  )
}

function PlaylistPicker({ value, onChange, error }: { value: string[]; onChange: (v: string[]) => void; error?: string }) {
  const { data } = useMedia({ folder: 'all', kind: 'video', search: '' })
  const videos = data ?? []
  const byId = new Map(videos.map((v) => [v.id, v]))
  const move = (i: number, d: -1 | 1) => {
    const next = [...value]
    const j = i + d
    if (j < 0 || j >= next.length) return
    ;[next[i], next[j]] = [next[j], next[i]]
    onChange(next)
  }
  return (
    <div className="space-y-2">
      <Label id="playlist-order-label">Videos, in play order</Label>
      {value.length > 0 && (
        <ol aria-labelledby="playlist-order-label" className="divide-y divide-border rounded-md border border-border">
          {value.map((id, i) => (
            <li key={id} className="flex items-center gap-2 px-2 py-1.5 text-sm">
              <span className="tabular w-5 text-right text-xs text-muted-foreground">{i + 1}</span>
              <span className="flex-1 truncate">{byId.get(id)?.name ?? 'Missing video'}</span>
              <Button type="button" variant="ghost" size="icon-sm" className="size-6" aria-label="Move up" onClick={() => move(i, -1)}>↑</Button>
              <Button type="button" variant="ghost" size="icon-sm" className="size-6" aria-label="Move down" onClick={() => move(i, 1)}>↓</Button>
              <Button type="button" variant="ghost" size="icon-sm" className="size-6" aria-label="Remove" onClick={() => onChange(value.filter((x) => x !== id))}>×</Button>
            </li>
          ))}
        </ol>
      )}
      <div className="max-h-40 overflow-y-auto rounded-md border border-dashed border-border-strong p-1">
        {videos.filter((v) => !value.includes(v.id)).map((v) => (
          <button key={v.id} type="button" onClick={() => onChange([...value, v.id])} className="flex w-full items-center justify-between rounded px-2 py-1 text-left text-sm hover:bg-accent">
            <span className="truncate">{v.name}</span><span className="text-xs text-muted-foreground">Add</span>
          </button>
        ))}
        {!videos.length && <p className="px-2 py-2 text-xs text-muted-foreground">Upload videos in Media first.</p>}
      </div>
      <p className="text-xs text-muted-foreground">Videos with the same resolution and codecs join most smoothly; Streamly re-encodes the result.</p>
      <FieldError message={error} />
    </div>
  )
}
