import { Loader2, Play, RotateCcw, Square } from 'lucide-react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { useCan } from '@/features/auth/api'
import type { Broadcast } from '@/types/api'
import { isActive, useBroadcastAction } from './api'

/** Start / Stop / Restart, shown according to the broadcast's state. */
export function BroadcastControls({ broadcast, size = 'default', compact = false }: { broadcast: Pick<Broadcast, 'id' | 'name' | 'status'>; size?: 'default' | 'sm'; compact?: boolean }) {
  const canControl = useCan('broadcasts.control')
  const action = useBroadcastAction()
  if (!canControl) return null
  const busy = action.isPending
  const run = (a: 'start' | 'stop' | 'restart') =>
    action.mutate({ id: broadcast.id, action: a }, {
      onSuccess: () => toast.success(a === 'start' ? `Starting ${broadcast.name}` : a === 'stop' ? `Stopping ${broadcast.name}` : `Restarting ${broadcast.name}`),
      onError: (e) => toast.error(e.message),
    })

  if (broadcast.status === 'stopping') {
    return <Button size={size} variant="outline" disabled><Loader2 className="animate-spin" /> Stopping</Button>
  }
  if (isActive(broadcast.status)) {
    return (
      <div className="flex items-center gap-2">
        {!compact && <Button size={size} variant="outline" disabled={busy} onClick={() => run('restart')}><RotateCcw /> Restart</Button>}
        <Button size={size} variant="destructive" disabled={busy} onClick={() => run('stop')}><Square className="fill-current" /> Stop</Button>
      </div>
    )
  }
  return (
    <Button size={size} disabled={busy} onClick={() => run('start')}>
      {busy ? <Loader2 className="animate-spin" /> : <Play className="fill-current" />} Go live
    </Button>
  )
}
