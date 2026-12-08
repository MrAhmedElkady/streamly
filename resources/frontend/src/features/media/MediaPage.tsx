import { useQueryClient } from '@tanstack/react-query'
import { FileAudio, FolderOpen, FolderPlus, Loader2, MoreHorizontal, Search, Type, Upload, X } from 'lucide-react'
import { useCallback, useRef, useState } from 'react'
import { useNavigate } from 'react-router'
import { toast } from 'sonner'
import { ConfirmDialog } from '@/components/ConfirmDialog'
import { EmptyState } from '@/components/EmptyState'
import { PageHeader } from '@/components/PageHeader'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import {
  DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuSub, DropdownMenuSubContent,
  DropdownMenuSubTrigger, DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'
import { useCan } from '@/features/auth/api'
import { api } from '@/lib/api'
import { formatBytes, formatDuration } from '@/lib/format'
import { cn } from '@/lib/utils'
import type { MediaAsset, MediaFolder } from '@/types/api'
import { fontFamilyFor, mediaKey, useDeleteAsset, useFolderMutations, useFolders, useMedia, useUpdateAsset } from './api'
import { uploadFile } from './upload'

interface UploadItem {
  key: string
  name: string
  progress: number
  error?: string
  controller: AbortController
}

export function MediaPage() {
  const [folder, setFolder] = useState('all')
  const [kind, setKind] = useState('')
  const [search, setSearch] = useState('')
  const { data, isPending } = useMedia({ folder, kind, search })
  const folders = useFolders()
  const canManage = useCan('media.manage')
  const [uploads, setUploads] = useState<UploadItem[]>([])
  const [dragging, setDragging] = useState(false)
  const [preview, setPreview] = useState<MediaAsset | null>(null)
  const fileInput = useRef<HTMLInputElement>(null)
  const qc = useQueryClient()

  const startUploads = useCallback((files: FileList | File[]) => {
    const target = folder === 'all' || folder === 'root' ? null : folder
    for (const file of Array.from(files)) {
      const item: UploadItem = { key: `${file.name}-${Date.now()}-${Math.random()}`, name: file.name, progress: 0, controller: new AbortController() }
      setUploads((u) => [...u, item])
      const patch = (p: Partial<UploadItem>) => setUploads((u) => u.map((x) => (x.key === item.key ? { ...x, ...p } : x)))
      uploadFile(file, target, (progress) => patch({ progress }), item.controller.signal)
        .then((asset) => {
          setUploads((u) => u.filter((x) => x.key !== item.key))
          toast.success(`Uploaded ${asset.name}`)
          qc.invalidateQueries({ queryKey: mediaKey })
        })
        .catch((err) => {
          if (err?.name === 'AbortError') {
            setUploads((u) => u.filter((x) => x.key !== item.key))
            return
          }
          const msg = err?.fields?.file?.[0] ?? err?.message ?? 'Upload failed'
          patch({ error: msg })
        })
    }
  }, [folder, qc])

  return (
    <div
      className="relative flex min-h-full flex-col"
      onDragOver={(e) => { if (canManage) { e.preventDefault(); setDragging(true) } }}
      onDragLeave={(e) => { if (e.currentTarget === e.target) setDragging(false) }}
      onDrop={(e) => { e.preventDefault(); setDragging(false); if (canManage && e.dataTransfer.files.length) startUploads(e.dataTransfer.files) }}
    >
      <PageHeader
        title="Media"
        description="Logos, images and videos for overlays and file broadcasts. Drop files anywhere on this page to upload."
        actions={canManage && (
          <>
            <input ref={fileInput} type="file" multiple hidden accept="image/png,image/jpeg,image/webp,image/gif,image/svg+xml,video/*,audio/*,.ttf,.otf"
              onChange={(e) => { if (e.target.files) startUploads(e.target.files); e.target.value = '' }} />
            <Button onClick={() => fileInput.current?.click()}><Upload /> Upload</Button>
          </>
        )}
      />
      <div className="flex min-h-0 flex-1 flex-col md:flex-row">
        <FolderList folders={folders.data ?? []} current={folder} onSelect={setFolder} canManage={canManage} />
        <div className="min-w-0 flex-1 px-[var(--gutter)] py-5">
          <div className="mb-4 flex flex-wrap items-center gap-2">
            <div className="relative">
              <Search className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" />
              <Input value={search} onChange={(e) => setSearch(e.target.value)} placeholder="Search by name" aria-label="Search media" className="w-56 pl-8" />
            </div>
            <ToggleGroup type="single" variant="outline" size="sm" value={kind || 'all'} onValueChange={(v) => setKind(v === 'all' || !v ? '' : v)}>
              {[['all', 'All'], ['image', 'Images'], ['video', 'Videos'], ['audio', 'Audio'], ['font', 'Fonts']].map(([v, l]) => (
                <ToggleGroupItem key={v} value={v} className="px-3 text-xs">{l}</ToggleGroupItem>
              ))}
            </ToggleGroup>
          </div>

          {uploads.length > 0 && <UploadList uploads={uploads} onDismiss={(key) => setUploads((u) => u.filter((x) => x.key !== key))} />}

          {isPending ? (
            <div className="grid grid-cols-[repeat(auto-fill,minmax(11rem,1fr))] gap-3">
              {Array.from({ length: 8 }).map((_, i) => <Skeleton key={i} className="aspect-[4/3] w-full" />)}
            </div>
          ) : !data?.length ? (
            <EmptyState icon={FolderOpen} title={search || kind ? 'Nothing matches' : 'No media here yet'}
              description={search || kind ? 'Try a different search or filter.' : 'Upload PNG, JPEG, WebP, GIF or SVG images, videos, audio, or TTF/OTF fonts. Up to 25 MB for images; large videos upload in pieces.'}>
              {canManage && !search && !kind && <Button size="sm" onClick={() => fileInput.current?.click()}><Upload /> Upload files</Button>}
            </EmptyState>
          ) : (
            <div className="grid grid-cols-[repeat(auto-fill,minmax(11rem,1fr))] gap-3">
              {data.map((a) => <AssetCard key={a.id} asset={a} folders={folders.data ?? []} canManage={canManage} onOpen={() => setPreview(a)} />)}
            </div>
          )}
        </div>
      </div>

      {dragging && (
        <div className="pointer-events-none absolute inset-2 z-20 grid place-items-center rounded-lg border-2 border-dashed border-brand bg-background/80">
          <p className="text-lg font-medium">Drop to upload{folder !== 'all' && folder !== 'root' ? ' into this folder' : ''}</p>
        </div>
      )}
      <PreviewDialog asset={preview} onClose={() => setPreview(null)} />
    </div>
  )
}

function FolderList({ folders, current, onSelect, canManage }: { folders: MediaFolder[]; current: string; onSelect: (id: string) => void; canManage: boolean }) {
  const { create, rename, remove } = useFolderMutations()
  const [naming, setNaming] = useState<{ id?: string; name: string } | null>(null)
  const item = (id: string, label: string) => (
    <button type="button" onClick={() => onSelect(id)}
      className={cn('flex h-8 w-full items-center rounded-md px-2.5 text-left text-[0.8125rem] text-muted-foreground hover:bg-accent hover:text-foreground',
        current === id && 'bg-accent text-foreground')}>
      <span className="truncate">{label}</span>
    </button>
  )
  const submit = () => {
    if (!naming?.name.trim()) return
    const opts = { onSuccess: () => setNaming(null), onError: (e: Error) => toast.error((e as { fields?: Record<string, string[]> }).fields?.name?.[0] ?? e.message) }
    if (naming.id) rename.mutate({ id: naming.id, name: naming.name }, opts)
    else create.mutate(naming.name, opts)
  }
  return (
    <nav aria-label="Folders" className="border-b border-border px-3 py-4 md:w-56 md:shrink-0 md:border-r md:border-b-0">
      <div className="mb-1 flex items-center justify-between px-2.5">
        <p className="text-2xs font-medium text-subtle-foreground">Folders</p>
        {canManage && <Button variant="ghost" size="icon-sm" className="size-6" aria-label="New folder" onClick={() => setNaming({ name: '' })}><FolderPlus className="size-3.5" /></Button>}
      </div>
      {item('all', 'All files')}
      {item('root', 'Not in a folder')}
      {folders.map((f) => (
        <div key={f.id} className="group relative">
          {item(f.id, f.name)}
          {canManage && (
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <Button variant="ghost" size="icon-sm" className="absolute top-1 right-1 size-6 opacity-0 group-hover:opacity-100 focus-visible:opacity-100" aria-label={`Folder actions for ${f.name}`}><MoreHorizontal className="size-3.5" /></Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end">
                <DropdownMenuItem onSelect={() => setNaming({ id: f.id, name: f.name })}>Rename</DropdownMenuItem>
                <DropdownMenuItem className="text-status-fail" onSelect={() => remove.mutate(f.id, {
                  onSuccess: () => { if (current === f.id) onSelect('all') }, onError: (e) => toast.error(e.message),
                })}>Delete</DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          )}
        </div>
      ))}
      <Dialog open={!!naming} onOpenChange={(o) => !o && setNaming(null)}>
        <DialogContent className="bg-popover sm:max-w-sm">
          <DialogHeader><DialogTitle>{naming?.id ? 'Rename folder' : 'New folder'}</DialogTitle></DialogHeader>
          <form onSubmit={(e) => { e.preventDefault(); submit() }}>
            <Input autoFocus aria-label="Folder name" value={naming?.name ?? ''} onChange={(e) => setNaming((n) => (n ? { ...n, name: e.target.value } : n))} />
          </form>
          <DialogFooter>
            <Button variant="outline" onClick={() => setNaming(null)}>Cancel</Button>
            <Button onClick={submit} disabled={create.isPending || rename.isPending}>{naming?.id ? 'Rename' : 'Create folder'}</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </nav>
  )
}

function UploadList({ uploads, onDismiss }: { uploads: UploadItem[]; onDismiss: (key: string) => void }) {
  return (
    <ul className="mb-4 divide-y divide-border rounded-lg border border-border bg-surface" aria-label="Uploads">
      {uploads.map((u) => (
        <li key={u.key} className="flex items-center gap-3 px-3 py-2 text-[0.8125rem]">
          <span className="min-w-0 flex-1 truncate">{u.name}</span>
          {u.error ? (
            <span className="max-w-[60%] truncate text-xs text-status-fail" title={u.error}>{u.error}</span>
          ) : (
            <span className="flex w-48 items-center gap-2">
              <span className="h-1.5 flex-1 overflow-hidden rounded-full bg-surface-sunken">
                <span className="block h-full bg-brand transition-[width]" style={{ width: `${Math.round(u.progress * 100)}%` }} />
              </span>
              <span className="tabular w-10 text-right text-xs text-muted-foreground">{u.progress >= 1 ? <Loader2 className="ml-auto size-3.5 animate-spin" /> : `${Math.round(u.progress * 100)}%`}</span>
            </span>
          )}
          <Button variant="ghost" size="icon-sm" className="size-6" aria-label={u.error ? 'Dismiss' : 'Cancel upload'}
            onClick={() => (u.error ? onDismiss(u.key) : u.controller.abort())}><X className="size-3.5" /></Button>
        </li>
      ))}
    </ul>
  )
}

function AssetCard({ asset: a, folders, canManage, onOpen }: { asset: MediaAsset; folders: MediaFolder[]; canManage: boolean; onOpen: () => void }) {
  const update = useUpdateAsset()
  const del = useDeleteAsset()
  const navigate = useNavigate()
  const [renaming, setRenaming] = useState(false)
  const [name, setName] = useState(a.name)

  const useAsSource = async () => {
    try {
      const src = await api.post<{ id: string }>('sources', { name: a.name, type: 'file', file_path: a.source_path, options: { loop: true, reconnect: false } })
      toast.success(`Created source ${a.name}`, { action: { label: 'Open sources', onClick: () => navigate('/sources') } })
      return src
    } catch (e) {
      toast.error((e as Error).message)
    }
  }

  const meta = [
    a.width && a.height ? `${a.width}×${a.height}` : null,
    a.duration_ms ? formatDuration(a.duration_ms) : null,
    formatBytes(a.size_bytes),
  ].filter(Boolean).join(', ')

  return (
    <div className="group overflow-hidden rounded-lg border border-border bg-surface">
      <button type="button" onClick={onOpen} className="relative block aspect-[4/3] w-full overflow-hidden bg-[repeating-conic-gradient(#2a2e33_0%_25%,#24272b_0%_50%)] bg-[length:16px_16px] focus-visible:outline-2 focus-visible:outline-ring" aria-label={`Preview ${a.name}`}>
        {a.kind === 'font' ? (
          <span className="grid h-full place-items-center bg-surface-raised text-3xl" style={{ fontFamily: fontFamilyFor(`asset-${a.id}`) }}>Aa أب</span>
        ) : a.kind === 'audio' && !a.has_thumbnail ? (
          <span className="grid h-full place-items-center bg-surface-raised"><FileAudio className="size-8 text-muted-foreground" /></span>
        ) : a.status === 'processing' ? (
          <span className="grid h-full place-items-center"><Loader2 className="size-5 animate-spin text-muted-foreground" /></span>
        ) : (
          <img src={a.thumbnail_url} alt="" loading="lazy" className="h-full w-full object-contain" />
        )}
        {a.kind === 'video' && <span className="absolute right-1.5 bottom-1.5 rounded bg-black/70 px-1.5 text-2xs text-white">Video</span>}
      </button>
      <div className="flex items-start gap-1 px-3 py-2">
        <div className="min-w-0 flex-1">
          {renaming ? (
            <form onSubmit={(e) => { e.preventDefault(); update.mutate({ id: a.id, name }, { onSuccess: () => setRenaming(false), onError: (er) => toast.error(er.message) }) }}>
              <Input autoFocus value={name} onChange={(e) => setName(e.target.value)} onBlur={() => setRenaming(false)} className="h-7 text-xs" aria-label="New name" />
            </form>
          ) : (
            <p className="truncate text-[0.8125rem] font-medium" title={a.name}>{a.name}</p>
          )}
          <p className="tabular truncate text-xs text-muted-foreground">{meta}</p>
        </div>
        {canManage && (
          <DropdownMenu>
            <DropdownMenuTrigger asChild><Button variant="ghost" size="icon-sm" className="size-7" aria-label={`Actions for ${a.name}`}><MoreHorizontal /></Button></DropdownMenuTrigger>
            <DropdownMenuContent align="end">
              <DropdownMenuItem onSelect={() => { setName(a.name); setRenaming(true) }}>Rename</DropdownMenuItem>
              <DropdownMenuSub>
                <DropdownMenuSubTrigger>Move to</DropdownMenuSubTrigger>
                <DropdownMenuSubContent>
                  <DropdownMenuItem onSelect={() => update.mutate({ id: a.id, folder_id: '' })}>Not in a folder</DropdownMenuItem>
                  {folders.map((f) => <DropdownMenuItem key={f.id} onSelect={() => update.mutate({ id: a.id, folder_id: f.id })}>{f.name}</DropdownMenuItem>)}
                </DropdownMenuSubContent>
              </DropdownMenuSub>
              {a.kind === 'video' && <DropdownMenuItem onSelect={useAsSource}>Use as a source</DropdownMenuItem>}
              {a.kind === 'font' && <DropdownMenuItem disabled><Type /> Available in the Studio</DropdownMenuItem>}
              <DropdownMenuSeparator />
              <ConfirmDialog
                trigger={<DropdownMenuItem onSelect={(e) => e.preventDefault()} className="text-status-fail">Delete</DropdownMenuItem>}
                title={`Delete ${a.name}?`}
                description="Files used by an overlay or a source can't be deleted until they're removed there. This can't be undone."
                confirmLabel="Delete file"
                destructive
                onConfirm={() => del.mutate(a.id, { onSuccess: () => toast.success('File deleted'), onError: (e) => toast.error(e.message) })}
              />
            </DropdownMenuContent>
          </DropdownMenu>
        )}
      </div>
    </div>
  )
}

function PreviewDialog({ asset, onClose }: { asset: MediaAsset | null; onClose: () => void }) {
  return (
    <Dialog open={!!asset} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="bg-popover sm:max-w-3xl">
        <DialogHeader><DialogTitle className="truncate">{asset?.name}</DialogTitle></DialogHeader>
        {asset && (
          <div className="grid place-items-center overflow-hidden rounded-md bg-[repeating-conic-gradient(#2a2e33_0%_25%,#24272b_0%_50%)] bg-[length:16px_16px]">
            {asset.kind === 'video' && <video src={asset.file_url} controls className="max-h-[60vh] w-full" />}
            {asset.kind === 'audio' && <audio src={asset.file_url} controls className="m-6 w-full" />}
            {asset.kind === 'image' && <img src={asset.file_url} alt={asset.name} className="max-h-[60vh] object-contain" />}
            {asset.kind === 'font' && <p className="p-8 text-4xl" style={{ fontFamily: fontFamilyFor(`asset-${asset.id}`) }}>The quick brown fox · مرحبا بكم</p>}
          </div>
        )}
        {asset && <p className="tabular text-xs text-muted-foreground">{asset.original_filename}, {asset.mime_type}, {formatBytes(asset.size_bytes)}</p>}
      </DialogContent>
    </Dialog>
  )
}
