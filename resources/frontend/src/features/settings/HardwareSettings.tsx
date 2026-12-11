import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Cpu, Loader2, RefreshCw } from 'lucide-react'
import { useEffect, useState } from 'react'
import { toast } from 'sonner'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { api, ApiError } from '@/lib/api'
import { useSettings } from './api'

interface GPU { vendor: string; name: string; driver?: string; memory_mb?: number; device?: string; index: number }
interface Caps { version: string; encoders: string[]; hardware_tried: Record<string, boolean>; hw_decoders?: string[]; hwaccels?: string[]; gpus?: GPU[] }
interface Hardware { encoder: string; decoder: string; nvenc_gpu: number; vaapi_device: string }

const ENCODERS = [
  { value: 'auto', label: 'Automatic (the best GPU that works)' },
  { value: 'nvenc', label: 'NVIDIA NVENC' },
  { value: 'qsv', label: 'Intel Quick Sync' },
  { value: 'vaapi', label: 'VAAPI (Intel, AMD)' },
  { value: 'amf', label: 'AMD AMF' },
  { value: 'off', label: 'Off: always the CPU' },
]
const DECODERS = [
  { value: 'auto', label: 'Automatic' },
  { value: 'cuda', label: 'NVIDIA (CUDA/NVDEC)' },
  { value: 'qsv', label: 'Intel Quick Sync' },
  { value: 'vaapi', label: 'VAAPI (Intel, AMD)' },
  { value: 'off', label: 'Off: decode on the CPU' },
]

export function HardwareSettings() {
  const qc = useQueryClient()
  const caps = useQuery({ queryKey: ['system', 'capabilities'], queryFn: () => api.get<Caps>('system/capabilities') })
  const settings = useSettings()
  const current = (settings.data?.settings as unknown as { hardware?: Hardware } | undefined)?.hardware
  const [v, setV] = useState<Hardware>({ encoder: 'auto', decoder: 'auto', nvenc_gpu: 0, vaapi_device: '/dev/dri/renderD128' })
  useEffect(() => { if (current) setV(current) }, [current])
  const save = useMutation({
    mutationFn: () => api.put('settings/hardware', { value: v }),
    onSuccess: () => { toast.success('Saved', { description: 'Broadcasts use it from their next start.' }); qc.invalidateQueries({ queryKey: ['settings'] }) },
    onError: (e) => toast.error(e instanceof ApiError ? (Object.values(e.fields)[0]?.[0] ?? e.message) : e.message),
  })
  const redetect = useMutation({
    mutationFn: () => api.get<Caps>('system/capabilities?refresh=1'),
    onSuccess: (c) => { qc.setQueryData(['system', 'capabilities'], c); toast.success('Checked the hardware again') },
  })
  const c = caps.data
  const hwEncoders = Object.entries(c?.hardware_tried ?? {}).filter(([e]) => e.startsWith('h264_'))
  const working = hwEncoders.filter(([, ok]) => ok).map(([e]) => e.replace('h264_', ''))
  const pick = v.encoder === 'auto' ? working[0] : working.includes(v.encoder) ? v.encoder : undefined

  return (
    <div className="max-w-4xl space-y-4">
      <section className="rounded-lg border border-border bg-surface px-5 py-4">
        <div className="flex items-start gap-3">
          <Cpu className="mt-0.5 size-5 shrink-0 text-muted-foreground" />
          <div className="min-w-0 flex-1 space-y-4">
            <div className="flex flex-wrap items-start justify-between gap-2">
              <div>
                <h2 className="font-medium">This server's hardware</h2>
                <p className="text-[0.8125rem] text-muted-foreground">Each GPU encoder and decoder is tried on this machine; only the ones that work are used.</p>
              </div>
              <Button variant="outline" size="sm" onClick={() => redetect.mutate()} disabled={redetect.isPending}>
                {redetect.isPending ? <Loader2 className="animate-spin" /> : <RefreshCw />} Check again
              </Button>
            </div>
            {!c ? <Loader2 className="size-4 animate-spin" /> : (
              <dl className="grid gap-3 text-[0.8125rem] sm:grid-cols-[10rem_1fr]">
                <dt className="text-muted-foreground">Graphics cards</dt>
                <dd>{c.gpus?.length ? c.gpus.map((g) => (
                  <p key={g.vendor + g.index}>{g.name}{g.memory_mb ? `, ${Math.round(g.memory_mb / 1024)} GB` : ''}{g.driver ? `, driver ${g.driver}` : ''}{g.device ? ` (${g.device})` : ''}</p>
                )) : <span className="text-muted-foreground">None found. Streamly encodes on the CPU.</span>}</dd>
                <dt className="text-muted-foreground">GPU encoders</dt>
                <dd className="flex flex-wrap gap-1.5">{hwEncoders.length ? hwEncoders.map(([e, ok]) => (
                  <Badge key={e} variant={ok ? 'secondary' : 'outline'} className={ok ? '' : 'text-subtle-foreground line-through'}>{e}{ok ? ' ✓' : ''}</Badge>
                )) : <span className="text-muted-foreground">This FFmpeg has none.</span>}</dd>
                <dt className="text-muted-foreground">GPU decoders</dt>
                <dd className="flex flex-wrap gap-1.5">{c.hw_decoders?.length ? c.hw_decoders.map((d) => <Badge key={d} variant="secondary">{d} ✓</Badge>)
                  : <span className="text-muted-foreground">None work here.</span>}</dd>
              </dl>
            )}
          </div>
        </div>
      </section>

      <section className="rounded-lg border border-border bg-surface px-5 py-4">
        <form className="space-y-4" onSubmit={(e) => { e.preventDefault(); save.mutate() }}>
          <div>
            <h2 className="font-medium">GPU acceleration</h2>
            <p className="text-[0.8125rem] text-muted-foreground">
              Profiles made for the CPU (x264/x265) encode on the GPU instead, at the same size, frame rate and bitrate. A GPU handles many more broadcasts than
              the CPU. If a broadcast fails because of the GPU (a driver error, NVIDIA's session limit), its next attempts run on the CPU for 30 minutes.
            </p>
          </div>
          <div className="grid gap-3 sm:grid-cols-2">
            <div className="space-y-1.5">
              <Label htmlFor="hw-enc">Encode on</Label>
              <Select value={v.encoder} onValueChange={(encoder) => setV({ ...v, encoder })}>
                <SelectTrigger id="hw-enc" className="w-full"><SelectValue /></SelectTrigger>
                <SelectContent>{ENCODERS.map((o) => <SelectItem key={o.value} value={o.value}>{o.label}</SelectItem>)}</SelectContent>
              </Select>
              <p className="text-xs text-muted-foreground">
                {v.encoder === 'off' ? 'The CPU encodes every broadcast.' : pick ? `Broadcasts here will encode with ${pick.toUpperCase()}.` : 'No working GPU encoder here: the CPU encodes.'}
              </p>
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="hw-dec">Decode the source on</Label>
              <Select value={v.decoder} onValueChange={(decoder) => setV({ ...v, decoder })}>
                <SelectTrigger id="hw-dec" className="w-full"><SelectValue /></SelectTrigger>
                <SelectContent>{DECODERS.map((o) => <SelectItem key={o.value} value={o.value}>{o.label}</SelectItem>)}</SelectContent>
              </Select>
              <p className="text-xs text-muted-foreground">Decoding on the GPU saves CPU too; overlays still work. Codecs the GPU can't decode fall back to the CPU.</p>
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="hw-gpu">NVIDIA card number</Label>
              <Input id="hw-gpu" type="number" min={0} max={15} value={v.nvenc_gpu} onChange={(e) => setV({ ...v, nvenc_gpu: Number(e.target.value) || 0 })} />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="hw-dev">VAAPI / Quick Sync device</Label>
              <Input id="hw-dev" value={v.vaapi_device} onChange={(e) => setV({ ...v, vaapi_device: e.target.value })} spellCheck={false} />
            </div>
          </div>
          <Button type="submit" disabled={save.isPending}>{save.isPending && <Loader2 className="animate-spin" />} Save</Button>
        </form>
      </section>
    </div>
  )
}
