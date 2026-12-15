import { useQueryClient } from '@tanstack/react-query'
import { Pencil } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import { useCan } from '@/features/auth/api'
import { api } from '@/lib/api'
import type { Server } from './api'

/** Name a server and note what it carries ("beIN channels for Kora Live"). */
export function EditServerDialog({ server }: { server: Server }) {
  const can = useCan('servers.manage')
  const qc = useQueryClient()
  const [open, setOpen] = useState(false)
  const [name, setName] = useState(server.name)
  const [description, setDescription] = useState(server.description ?? '')
  const [busy, setBusy] = useState(false)
  if (!can) return null
  const save = async () => {
    setBusy(true)
    try {
      await api.patch(`servers/${server.id}`, { name, description })
      toast.success('Server saved')
      await qc.invalidateQueries({ queryKey: ['servers'] })
      setOpen(false)
    } catch (e) {
      toast.error((e as Error).message)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Dialog open={open} onOpenChange={(o) => { setOpen(o); if (o) { setName(server.name); setDescription(server.description ?? '') } }}>
      <Button variant="ghost" size="sm" onClick={() => setOpen(true)}><Pencil /> Edit</Button>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Edit {server.name}</DialogTitle>
          <DialogDescription>The description shows on the server and next to its broadcasts, so it is clear what runs where.</DialogDescription>
        </DialogHeader>
        <div className="space-y-4">
          <div className="space-y-1.5">
            <Label htmlFor="srv-name">Name</Label>
            <Input id="srv-name" value={name} maxLength={80} onChange={(e) => setName(e.target.value)} />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="srv-desc">Description</Label>
            <Textarea id="srv-desc" rows={3} maxLength={1000} value={description} placeholder="e.g. Kora Live: beIN 1–3, overlays from the Studio"
              onChange={(e) => setDescription(e.target.value)} />
          </div>
        </div>
        <DialogFooter>
          <Button variant="ghost" onClick={() => setOpen(false)}>Cancel</Button>
          <Button disabled={busy || !name.trim()} onClick={save}>{busy ? 'Saving…' : 'Save'}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
