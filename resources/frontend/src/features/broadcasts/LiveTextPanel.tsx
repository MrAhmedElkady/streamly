import { Loader2, Send } from 'lucide-react'
import { useEffect, useState } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { useCan } from '@/features/auth/api'
import type { Broadcast } from '@/types/api'
import { useLiveTexts, useSetLiveText, type LiveText } from './api'

/** Change overlay texts on air; FFmpeg picks them up within a frame. */
export function LiveTextPanel({ broadcast: b }: { broadcast: Broadcast }) {
  const on = b.status === 'live' && !!b.overlay_template_id
  const { data } = useLiveTexts(b.id, on)
  const canControl = useCan('broadcasts.control')
  if (!on || !data?.length) return null
  return (
    <section aria-labelledby="livetext-title" className="rounded-lg border border-border bg-surface">
      <div className="border-b border-border px-4 py-2.5">
        <h2 id="livetext-title" className="text-base font-medium">Overlay text</h2>
        <p className="text-xs text-muted-foreground">Changes appear on air right away, without restarting.</p>
      </div>
      <div className="space-y-3 px-4 py-3">
        {data.map((t) => <Row key={t.key} broadcastId={b.id} item={t} disabled={!canControl} />)}
      </div>
    </section>
  )
}

function Row({ broadcastId, item, disabled }: { broadcastId: string; item: LiveText; disabled: boolean }) {
  const [text, setText] = useState(item.text)
  const set = useSetLiveText(broadcastId)
  useEffect(() => setText(item.text), [item.text])
  const changed = text !== item.text
  return (
    <form className="space-y-1" onSubmit={(e) => {
      e.preventDefault()
      set.mutate({ key: item.key, text }, { onSuccess: () => toast.success(`${item.label} updated on air`), onError: (er) => toast.error(er.message) })
    }}>
      <label className="text-xs text-muted-foreground" htmlFor={`lt-${item.key}`}>{item.label}</label>
      <div className="flex gap-2">
        <input id={`lt-${item.key}`} dir="auto" value={text} disabled={disabled} onChange={(e) => setText(e.target.value)}
          className="h-[var(--control-h)] min-w-0 flex-1 rounded-md border border-input bg-surface-sunken/60 px-3 text-sm outline-none focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50" />
        <Button type="submit" size="sm" disabled={disabled || !changed || set.isPending}>
          {set.isPending ? <Loader2 className="animate-spin" /> : <Send />} Put on air
        </Button>
      </div>
    </form>
  )
}
