import { ChevronLeft, Grid2x2Check, Layers, Loader2, Radio, Redo2, ScanEye, SlidersHorizontal, Undo2 } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { Link, useBlocker, useParams } from 'react-router'
import { toast } from 'sonner'
import {
  AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import { Button, buttonVariants } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import { useCan } from '@/features/auth/api'
import { isActive, useBroadcastAction, useBroadcasts } from '@/features/broadcasts/api'
import { useImages } from '@/features/media/api'
import { useSources } from '@/features/sources/api'
import { ApiError } from '@/lib/api'
import { cn } from '@/lib/utils'
import type { MediaAsset } from '@/types/api'
import { renderPreview, useSaveTemplate, useTemplate } from './api'
import { LayersPanel } from './LayersPanel'
import { OnAirPanel } from './OnAirPanel'
import { PropertiesPanel } from './PropertiesPanel'
import { Stage } from './Stage'
import { useStudio } from './store'
import { TimelineBar } from './TimelineBar'

export function StudioEditor() {
  const { id = '' } = useParams()
  const { data: template, isPending, error } = useTemplate(id)
  const load = useStudio((s) => s.load)
  const scene = useStudio((s) => s.scene)
  const loadedId = useMemo(() => ({ id: '' }), [])

  useEffect(() => {
    if (template?.scene && loadedId.id !== template.id) {
      loadedId.id = template.id
      load(template.scene, template.name)
    }
  }, [template, load, loadedId])

  if (isPending || (template && !scene)) return <div className="p-6"><Skeleton className="h-[70vh] w-full" /></div>
  if (error || !template) {
    return (
      <div className="p-6">
        <p className="font-medium">Couldn't open this overlay.</p>
        <Button asChild variant="outline" size="sm" className="mt-3"><Link to="/studio">Back to overlays</Link></Button>
      </div>
    )
  }
  return <Editor templateId={template.id} description={template.description} />
}

function Editor({ templateId, description }: { templateId: string; description: string }) {
  const scene = useStudio((s) => s.scene)!
  const name = useStudio((s) => s.name)
  const dirty = useStudio((s) => s.dirty)
  const canUndo = useStudio((s) => s.past.length > 0)
  const canRedo = useStudio((s) => s.future.length > 0)
  const showSafe = useStudio((s) => s.showSafeArea)
  const time = useStudio((s) => s.time)
  const bgSource = useStudio((s) => s.backgroundSourceId)
  const { setName, undo, redo, markSaved, toggleSafeArea, setBackgroundSource } = useStudio.getState()
  const canManage = useCan('overlays.manage')
  const save = useSaveTemplate(templateId)
  const images = useImages()
  const sources = useSources()
  const [startedAt] = useState(() => Date.now())
  const [side, setSide] = useState<'properties' | 'layers' | 'onair'>('properties')
  const broadcasts = useBroadcasts()
  const liveCount = (broadcasts.data ?? []).filter((b) => b.overlay_template_id === templateId && isActive(b.status)).length
  const [preview, setPreview] = useState<{ url: string | null; loading: boolean; error?: string } | null>(null)

  const assets = useMemo(() => new Map<string, MediaAsset>((images.data ?? []).map((a) => [a.id, a])), [images.data])

  const blocker = useBlocker(({ currentLocation, nextLocation }) => dirty && currentLocation.pathname !== nextLocation.pathname)
  useEffect(() => {
    const onBeforeUnload = (e: BeforeUnloadEvent) => { if (useStudio.getState().dirty) e.preventDefault() }
    window.addEventListener('beforeunload', onBeforeUnload)
    return () => window.removeEventListener('beforeunload', onBeforeUnload)
  }, [])

  const restart = useBroadcastAction()
  const onSave = () => {
    // A field being edited commits on blur: commit it first, then save what
    // the store holds (not this render's copy).
    if (document.activeElement instanceof HTMLElement) document.activeElement.blur()
    setTimeout(() => {
      const st = useStudio.getState()
      if (st.scene) doSave(st.name, st.scene)
    }, 0)
  }
  const doSave = (name: string, scene: NonNullable<ReturnType<typeof useStudio.getState>['scene']>) =>
    save.mutate({ name: name.trim() || 'Untitled overlay', description, scene }, {
      onSuccess: (t) => {
        markSaved()
        const live = t.live ?? []
        useStudio.getState().setLiveApply(live)
        const applied = live.filter((r) => r.applied)
        const pending = live.filter((r) => !r.applied)
        if (!live.length) toast.success('Overlay saved')
        else if (applied.length) toast.success('Overlay saved and on air', { description: `On air on ${applied.map((r) => r.name).join(', ')} in a few seconds, no restart.` })
        for (const r of pending) {
          toast.warning(`${r.name}: restart to apply`, {
            description: r.reason, duration: 15000,
            action: { label: 'Restart', onClick: () => restart.mutate({ id: r.broadcast_id, action: 'restart' }, { onSuccess: () => toast.success(`Restarting ${r.name}`), onError: (e) => toast.error(e.message) }) },
          })
        }
      },
      onError: (e) => toast.error(e instanceof ApiError ? (e.fields.scene?.[0] ?? e.fields.name?.[0] ?? e.message) : e.message, { duration: 8000 }),
    })

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 's') { e.preventDefault(); if (canManage) onSave() }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  })

  const runPreview = async () => {
    setPreview({ url: null, loading: true })
    try {
      const url = await renderPreview(scene, bgSource, time)
      setPreview({ url, loading: false })
    } catch (e) {
      setPreview({ url: null, loading: false, error: (e as Error).message })
    }
  }

  return (
    <div className="flex h-full min-h-0 flex-col">
      <div className="flex flex-wrap items-center gap-2 border-b border-border bg-surface px-3 py-2">
        <Button asChild variant="ghost" size="icon-sm" aria-label="Back to overlays"><Link to="/studio"><ChevronLeft /></Link></Button>
        <Input value={name} onChange={(e) => setName(e.target.value)} aria-label="Overlay name" className="h-8 min-w-0 flex-1 border-transparent bg-transparent font-medium hover:border-input sm:w-56 sm:flex-none" disabled={!canManage} />
        <span className={cn('text-xs', dirty ? 'text-status-warn' : 'text-subtle-foreground')}>{dirty ? 'Unsaved' : 'Saved'}<span className="hidden sm:inline">{dirty ? ' changes' : ''}</span></span>
        <div className="flex w-full flex-wrap items-center gap-1 sm:ml-auto sm:w-auto">
          <Button variant="ghost" size="icon-sm" aria-label="Undo" title="Undo (Ctrl+Z)" disabled={!canUndo} onClick={undo}><Undo2 /></Button>
          <Button variant="ghost" size="icon-sm" aria-label="Redo" title="Redo (Ctrl+Shift+Z)" disabled={!canRedo} onClick={redo}><Redo2 /></Button>
          <Button variant="ghost" size="icon-sm" aria-label="Safe area guides" title="Title and action safe areas" aria-pressed={showSafe}
            className={cn(showSafe && 'text-brand')} onClick={toggleSafeArea}><Grid2x2Check /></Button>
          <select aria-label="Preview background" value={bgSource ?? ''} onChange={(e) => setBackgroundSource(e.target.value || null)}
            className="h-8 min-w-0 flex-1 rounded-md border border-input bg-surface-sunken/60 px-2 text-xs sm:max-w-44 sm:flex-none">
            <option value="">Checkerboard background</option>
            {sources.data?.map((s) => <option key={s.id} value={s.id}>Source: {s.name}</option>)}
          </select>
          <Button variant="outline" size="sm" onClick={runPreview} title="Render this frame with FFmpeg to check the real output"><ScanEye /> <span className="hidden sm:inline">Check with FFmpeg</span><span className="sm:hidden">Check</span></Button>
          {canManage && (
            <Button size="sm" onClick={onSave} disabled={save.isPending || !dirty}>
              {save.isPending && <Loader2 className="animate-spin" />} Save
            </Button>
          )}
        </div>
      </div>

      {/* Phones: canvas on top, panels underneath, the page scrolls.
          From md: canvas in the middle, panels at the sides. */}
      <div className="flex min-h-0 flex-1 flex-col overflow-y-auto md:flex-row md:overflow-hidden">
        <aside className="hidden w-64 shrink-0 border-r border-border bg-surface lg:block"><LayersPanel /></aside>
        <div className="flex h-[min(46dvh,22rem)] shrink-0 flex-col md:h-auto md:min-w-0 md:flex-1 md:shrink">
          <Stage assets={assets} backgroundSourceId={bgSource} startedAt={startedAt} />
          <TimelineBar />
        </div>
        <aside className="flex w-full shrink-0 flex-col border-t border-border bg-surface md:w-80 md:border-t-0 md:border-l">
          <div role="tablist" aria-label="Side panel" className="sticky top-0 z-10 flex shrink-0 gap-1 border-b border-border bg-surface px-2 py-1.5">
            {(['layers', 'properties', 'onair'] as const).map((t) => (
              <button key={t} type="button" role="tab" aria-selected={side === t} onClick={() => setSide(t)}
                className={cn('flex flex-1 items-center justify-center gap-1.5 rounded-md px-2 py-1.5 text-xs font-medium transition-colors md:py-1',
                  t === 'layers' && 'lg:hidden',
                  side === t ? 'bg-surface-raised text-foreground shadow-xs' : 'text-muted-foreground hover:text-foreground')}>
                {t === 'layers' ? <><Layers className="size-3.5" /> Layers</>
                  : t === 'properties' ? <><SlidersHorizontal className="size-3.5" /> Properties</>
                  : <><Radio className="size-3.5" /> On air{liveCount > 0 && <span className="size-1.5 rounded-full bg-status-live" />}</>}
              </button>
            ))}
          </div>
          <div className="md:min-h-0 md:flex-1 md:overflow-y-auto" role="tabpanel">
            {/* Wide screens show layers on the left, so this tab shows properties there. */}
            {side === 'layers' ? <><div className="lg:hidden"><LayersPanel /></div><div className="hidden lg:block"><PropertiesPanel /></div></> : null}
            {side === 'properties' ? <PropertiesPanel /> : null}
            {side === 'onair' ? <OnAirPanel templateId={templateId} /> : null}
          </div>
        </aside>
      </div>

      <Dialog open={!!preview} onOpenChange={(o) => { if (!o) { if (preview?.url) URL.revokeObjectURL(preview.url); setPreview(null) } }}>
        <DialogContent className="bg-popover sm:max-w-5xl">
          <DialogHeader>
            <DialogTitle>FFmpeg output at {(time / 1000).toFixed(1)} s</DialogTitle>
            <DialogDescription>This frame was rendered on the server by the same filter graph a broadcast uses. Small text differences against the canvas are normal; positions, fonts and colors should match.</DialogDescription>
          </DialogHeader>
          <div className="grid aspect-video place-items-center overflow-hidden rounded-md bg-[#0d0f11]">
            {preview?.loading && <Loader2 className="size-6 animate-spin text-muted-foreground" />}
            {preview?.error && <p className="max-w-lg p-6 text-center text-sm text-status-fail">{preview.error}</p>}
            {preview?.url && <img src={preview.url} alt="FFmpeg render" className="h-full w-full object-contain" />}
          </div>
        </DialogContent>
      </Dialog>

      <AlertDialog open={blocker.state === 'blocked'} onOpenChange={(o) => { if (!o) blocker.reset?.() }}>
        <AlertDialogContent className="bg-popover">
          <AlertDialogHeader>
            <AlertDialogTitle>Leave without saving?</AlertDialogTitle>
            <AlertDialogDescription>Your changes to this overlay will be lost.</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Keep editing</AlertDialogCancel>
            <AlertDialogAction className={buttonVariants({ variant: 'destructive' })} onClick={() => blocker.proceed?.()}>Leave</AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}
