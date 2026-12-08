import { zodResolver } from '@hookform/resolvers/zod'
import { Eye, EyeOff, Loader2 } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Controller, useForm } from 'react-hook-form'
import { toast } from 'sonner'
import { z } from 'zod'
import { applyServerErrors, FieldError } from '@/components/FieldError'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { ApiError } from '@/lib/api'
import type { Destination, DestinationPlatform } from '@/types/api'
import { PLATFORMS, usePlatformPresets, useSaveDestination } from './api'

const schema = z.object({
  name: z.string().trim().min(1, 'Enter a name.').max(120),
  platform: z.enum(['telegram', 'youtube', 'facebook', 'twitch', 'kick', 'custom_rtmp']),
  rtmp_url: z
    .string()
    .trim()
    .min(1, 'Enter the server URL.')
    .refine((v) => /^(rtmps?|srt):\/\/[^\s|[\]]+$/.test(v), 'Use an rtmp://, rtmps:// or srt:// URL.'),
  stream_key: z.string().trim().max(512).refine((v) => !/[\s|[\]]/.test(v), "Stream keys can't contain spaces or | [ ]."),
})
type Values = z.infer<typeof schema>

export function DestinationDialog({ open, onOpenChange, destination }: {
  open: boolean
  onOpenChange: (o: boolean) => void
  destination?: Destination
}) {
  const presets = usePlatformPresets()
  const save = useSaveDestination(destination?.id)
  const [showKey, setShowKey] = useState(false)
  const form = useForm<Values>({ resolver: zodResolver(schema) })
  const platform = form.watch('platform')
  const { errors } = form.formState

  useEffect(() => {
    if (!open) return
    setShowKey(false)
    form.reset({
      name: destination?.name ?? '',
      platform: destination?.platform ?? 'telegram',
      rtmp_url: destination?.rtmp_url ?? presets.data?.telegram ?? '',
      stream_key: '',
    })
  }, [open, destination, presets.data, form])

  const onPlatformChange = (p: DestinationPlatform) => {
    form.setValue('platform', p)
    const preset = presets.data?.[p]
    if (preset !== undefined && (!form.getValues('rtmp_url') || Object.values(presets.data ?? {}).includes(form.getValues('rtmp_url')))) {
      form.setValue('rtmp_url', preset)
    }
  }

  const onSubmit = form.handleSubmit((v) => {
    const payload = { name: v.name, platform: v.platform, rtmp_url: v.rtmp_url, ...(v.stream_key || !destination ? { stream_key: v.stream_key } : {}) }
    save.mutate(payload, {
      onSuccess: () => {
        toast.success(destination ? 'Destination saved' : 'Destination added')
        onOpenChange(false)
      },
      onError: (err) => {
        if (err instanceof ApiError && applyServerErrors(err.fields, form.setError as never)) return
        toast.error(err.message)
      },
    })
  })

  const help = PLATFORMS.find((p) => p.value === platform)?.keyHelp

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="bg-popover sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>{destination ? 'Edit destination' : 'Add a destination'}</DialogTitle>
          <DialogDescription>Stream keys are encrypted and never shown again after you save them.</DialogDescription>
        </DialogHeader>
        <form id="destination-form" onSubmit={onSubmit} noValidate className="space-y-5">
          <div className="space-y-1.5">
            <Label htmlFor="dest-name">Name</Label>
            <Input id="dest-name" placeholder="Channel live" aria-invalid={!!errors.name} {...form.register('name')} />
            <FieldError message={errors.name?.message} />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="dest-platform">Platform</Label>
            <Controller
              control={form.control}
              name="platform"
              render={({ field }) => (
                <Select value={field.value} onValueChange={(v) => onPlatformChange(v as DestinationPlatform)}>
                  <SelectTrigger id="dest-platform" className="w-full"><SelectValue /></SelectTrigger>
                  <SelectContent>
                    {PLATFORMS.map((p) => <SelectItem key={p.value} value={p.value}>{p.label}</SelectItem>)}
                  </SelectContent>
                </Select>
              )}
            />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="dest-url">Server URL</Label>
            <Input id="dest-url" spellCheck={false} autoComplete="off" aria-invalid={!!errors.rtmp_url} {...form.register('rtmp_url')} />
            <FieldError message={errors.rtmp_url?.message} />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="dest-key">Stream key</Label>
            <div className="relative">
              <Input
                id="dest-key"
                type={showKey ? 'text' : 'password'}
                autoComplete="new-password"
                spellCheck={false}
                placeholder={destination?.has_stream_key ? `Leave empty to keep ${destination.stream_key_hint ?? 'the current key'}` : ''}
                className="pr-10"
                aria-invalid={!!errors.stream_key}
                {...form.register('stream_key')}
              />
              <Button type="button" variant="ghost" size="icon-sm" className="absolute top-1/2 right-1 -translate-y-1/2 text-muted-foreground"
                aria-label={showKey ? 'Hide stream key' : 'Show stream key'} onClick={() => setShowKey((s) => !s)}>
                {showKey ? <EyeOff /> : <Eye />}
              </Button>
            </div>
            {help && <p className="text-xs text-muted-foreground">{help}</p>}
            <FieldError message={errors.stream_key?.message} />
          </div>
        </form>
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>Cancel</Button>
          <Button type="submit" form="destination-form" disabled={save.isPending}>
            {save.isPending && <Loader2 className="animate-spin" />}
            {destination ? 'Save destination' : 'Add destination'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
