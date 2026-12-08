import { Clapperboard, Copy, MoreHorizontal, Plus } from 'lucide-react'
import { useState } from 'react'
import { Link, useNavigate } from 'react-router'
import { toast } from 'sonner'
import { ConfirmDialog } from '@/components/ConfirmDialog'
import { EmptyState } from '@/components/EmptyState'
import { Page, PageHeader } from '@/components/PageHeader'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { useCan } from '@/features/auth/api'
import { TableSkeleton } from '@/features/sources/SourcesPage'
import { timeAgo } from '@/lib/format'
import { useCreateTemplate, useTemplateActions, useTemplates } from './api'

const SIZES = [
  { label: '1920×1080 (1080p)', width: 1920, height: 1080 },
  { label: '1280×720 (720p)', width: 1280, height: 720 },
  { label: '1080×1920 (vertical)', width: 1080, height: 1920 },
]

export function StudioListPage() {
  const { data, isPending } = useTemplates()
  const canManage = useCan('overlays.manage')
  const { duplicate, remove } = useTemplateActions()
  const create = useCreateTemplate()
  const navigate = useNavigate()
  const [open, setOpen] = useState(false)
  const [name, setName] = useState('')
  const [size, setSize] = useState(0)

  const onCreate = () => {
    const s = SIZES[size]
    create.mutate({ name: name.trim() || 'Untitled overlay', scene: { version: 1, canvas: { width: s.width, height: s.height }, elements: [] } }, {
      onSuccess: (t) => { setOpen(false); navigate(`/studio/${t.id}`) },
      onError: (e) => toast.error(e.message),
    })
  }

  return (
    <>
      <PageHeader
        title="Studio"
        description="Design logos, lower thirds, tickers and clocks that sit on top of your video. Attach an overlay to a broadcast to put it on air."
        actions={canManage && <Button onClick={() => { setName(''); setOpen(true) }}><Plus /> New overlay</Button>}
      />
      <Page>
        {isPending ? <TableSkeleton /> : !data?.length ? (
          <EmptyState icon={Clapperboard} title="No overlays yet" description="Create an overlay, add a logo or a lower third, and check the result with a real FFmpeg render before going live.">
            {canManage && <Button size="sm" onClick={() => setOpen(true)}><Plus /> New overlay</Button>}
          </EmptyState>
        ) : (
          <div className="grid grid-cols-[repeat(auto-fill,minmax(16rem,1fr))] gap-3">
            {data.map((t) => (
              <div key={t.id} className="group rounded-lg border border-border bg-surface">
                <Link to={`/studio/${t.id}`} className="block px-4 pt-4 pb-3 focus-visible:outline-none">
                  <div className="mb-3 grid aspect-video place-items-center rounded-md bg-[repeating-conic-gradient(#202326_0%_25%,#1a1c1f_0%_50%)] bg-[length:24px_24px] text-xs text-white/50">
                    {t.canvas.width}×{t.canvas.height}
                  </div>
                  <p className="truncate font-medium group-hover:text-brand">{t.name}</p>
                  <p className="text-xs text-muted-foreground">{t.element_count} {t.element_count === 1 ? 'element' : 'elements'}, edited {timeAgo(t.updated_at)}</p>
                </Link>
                {canManage && (
                  <div className="flex justify-end px-2 pb-2">
                    <DropdownMenu>
                      <DropdownMenuTrigger asChild><Button variant="ghost" size="icon-sm" aria-label={`Actions for ${t.name}`}><MoreHorizontal /></Button></DropdownMenuTrigger>
                      <DropdownMenuContent align="end">
                        <DropdownMenuItem onSelect={() => duplicate.mutate(t.id, { onSuccess: () => toast.success('Overlay duplicated'), onError: (e) => toast.error(e.message) })}><Copy /> Duplicate</DropdownMenuItem>
                        <ConfirmDialog
                          trigger={<DropdownMenuItem onSelect={(e) => e.preventDefault()} className="text-status-fail">Delete</DropdownMenuItem>}
                          title={`Delete ${t.name}?`}
                          description="Broadcasts using this overlay must be changed first. This can't be undone."
                          confirmLabel="Delete overlay"
                          destructive
                          onConfirm={() => remove.mutate(t.id, { onSuccess: () => toast.success('Overlay deleted'), onError: (e) => toast.error(e.message) })}
                        />
                      </DropdownMenuContent>
                    </DropdownMenu>
                  </div>
                )}
              </div>
            ))}
          </div>
        )}
      </Page>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent className="bg-popover sm:max-w-md">
          <DialogHeader>
            <DialogTitle>New overlay</DialogTitle>
            <DialogDescription>Match the canvas to your output. The video is fitted inside it before overlays are drawn.</DialogDescription>
          </DialogHeader>
          <form className="space-y-4" onSubmit={(e) => { e.preventDefault(); onCreate() }}>
            <div className="space-y-1.5">
              <Label htmlFor="ov-name">Name</Label>
              <Input id="ov-name" autoFocus value={name} onChange={(e) => setName(e.target.value)} placeholder="Evening show" />
            </div>
            <div className="space-y-1.5">
              <Label id="studio-canvas-label">Canvas</Label>
              <div role="radiogroup" aria-labelledby="studio-canvas-label" className="grid gap-1.5">
                {SIZES.map((s, i) => (
                  <label key={s.label} className="flex items-center gap-2 text-sm">
                    <input type="radio" name="size" checked={size === i} onChange={() => setSize(i)} className="accent-[var(--accent-color)]" />
                    {s.label}
                  </label>
                ))}
              </div>
            </div>
          </form>
          <DialogFooter>
            <Button variant="outline" onClick={() => setOpen(false)}>Cancel</Button>
            <Button onClick={onCreate} disabled={create.isPending}>Create overlay</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  )
}
