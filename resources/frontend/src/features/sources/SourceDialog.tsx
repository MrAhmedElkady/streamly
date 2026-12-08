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
import { useSaveSource } from './api'
import { sourceSchema, type SourceFormValues } from './schemas'

const TYPES = [
  { value: 'hls', label: 'HLS', hint: 'An .m3u8 playlist over HTTP(S).', placeholder: 'https://example.com/live/playlist.m3u8' },
  { value: 'rtmp', label: 'RTMP', hint: 'Pull from an RTMP server.', placeholder: 'rtmp://example.com/live/stream' },
  { value: 'srt', label: 'SRT', hint: 'Pull from an SRT listener.', placeholder: 'srt://example.com:9000' },
  { value: 'file', label: 'File', hint: 'A video file in the media folder.', placeholder: 'videos/intro.mp4' },
] as const

function defaults(source?: Source): SourceFormValues {
  return {
    name: source?.name ?? '',
    type: source?.type ?? 'hls',
    url: '',
    file_path: source?.file_path ?? '',
    timeout_seconds: source?.options.timeout_seconds ?? 15,
    reconnect: source?.options.reconnect ?? true,
    loop: source?.options.loop ?? false,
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
            <Label>Type</Label>
            <Controller
              control={form.control}
              name="type"
              render={({ field }) => (
                <ToggleGroup type="single" variant="outline" value={field.value} onValueChange={(v) => v && field.onChange(v)} className="w-full">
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

          {type === 'file' ? (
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

          <div className="grid grid-cols-2 gap-4">
            <div className="space-y-1.5">
              <Label htmlFor="source-timeout">Timeout (seconds)</Label>
              <Input id="source-timeout" type="number" min={3} max={120} className="tabular" {...form.register('timeout_seconds')} />
              <FieldError message={errors.timeout_seconds?.message} />
            </div>
            <div className="space-y-3 pt-6">
              {type === 'file' ? (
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
