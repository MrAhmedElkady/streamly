import { ListVideo, MoreHorizontal, Play, Plus, RefreshCw, Waypoints } from 'lucide-react'
import { useState } from 'react'
import { Link } from 'react-router'
import { toast } from 'sonner'
import { ConfirmDialog } from '@/components/ConfirmDialog'
import { EmptyState } from '@/components/EmptyState'
import { HealthBadge } from '@/components/HealthBadge'
import { PlayerDialog } from '@/components/LivePlayer'
import { Page, PageHeader } from '@/components/PageHeader'
import { Button } from '@/components/ui/button'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { Skeleton } from '@/components/ui/skeleton'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { useCan } from '@/features/auth/api'
import { formatBitrate, resolution, timeAgo } from '@/lib/format'
import type { Source } from '@/types/api'
import { useDeleteSource, useProbeSource, useSources } from './api'
import { SourceDialog } from './SourceDialog'

const TYPE_LABEL: Record<Source['type'], string> = { hls: 'HLS / HTTP', rtmp: 'RTMP', srt: 'SRT', file: 'File', playlist: 'Playlist' }

export function SourcesPage() {
  const { data, isPending, isError, refetch } = useSources()
  const canManage = useCan('sources.manage')
  const [editing, setEditing] = useState<Source | undefined>()
  const [open, setOpen] = useState(false)

  const openNew = () => {
    setEditing(undefined)
    setOpen(true)
  }

  return (
    <>
      <PageHeader
        title="Sources"
        description="HLS and IPTV streams, RTMP and SRT inputs, and media files you can broadcast from."
        actions={canManage && (
          <div className="flex flex-wrap gap-2">
            <Button variant="outline" asChild><Link to="/playlists"><ListVideo /> IPTV playlists</Link></Button>
            <Button onClick={openNew}><Plus /> Add source</Button>
          </div>
        )}
      />
      <Page>
        {isPending ? (
          <TableSkeleton />
        ) : isError ? (
          <EmptyState icon={Waypoints} title="Couldn't load sources" description="The server didn't respond. Check that Streamly is running.">
            <Button variant="outline" size="sm" onClick={() => refetch()}>Try again</Button>
          </EmptyState>
        ) : data.length === 0 ? (
          <EmptyState icon={Waypoints} title="No sources yet" description="Add the stream or file you want to broadcast. Streamly checks it right away and shows its resolution, frame rate and codecs.">
            {canManage && <Button size="sm" onClick={openNew}><Plus /> Add source</Button>}
            {canManage && <Button size="sm" variant="outline" asChild><Link to="/playlists"><ListVideo /> Add channels from an IPTV playlist</Link></Button>}
          </EmptyState>
        ) : (
          <SourceTable sources={data} canManage={canManage} onEdit={(s) => { setEditing(s); setOpen(true) }} />
        )}
      </Page>
      <SourceDialog open={open} onOpenChange={setOpen} source={editing} />
    </>
  )
}

function SourceTable({ sources, canManage, onEdit }: { sources: Source[]; canManage: boolean; onEdit: (s: Source) => void }) {
  const probe = useProbeSource()
  const del = useDeleteSource()
  const [playing, setPlaying] = useState<Source | null>(null)
  return (
    <div className="overflow-x-auto rounded-lg border border-border bg-surface">
      <PlayerDialog title={playing?.name ?? ''} src={playing ? `/api/v1/sources/${playing.id}/preview/index.m3u8` : null} onClose={() => setPlaying(null)} />
      <table className="table-cards w-full text-[0.8125rem] sm:min-w-[36rem]">
        <thead>
          <tr className="border-b border-border text-left text-xs text-muted-foreground">
            <th className="px-4 py-2.5 font-medium">Name</th>
            <th className="hidden px-4 py-2.5 font-medium lg:table-cell">Type</th>
            <th className="px-4 py-2.5 font-medium">Status</th>
            <th className="hidden px-4 py-2.5 font-medium sm:table-cell">Video</th>
            <th className="hidden px-4 py-2.5 font-medium lg:table-cell">Audio</th>
            <th className="hidden px-4 py-2.5 font-medium lg:table-cell">Checked</th>
            <th className="w-20 px-2" />
          </tr>
        </thead>
        <tbody>
          {sources.map((s) => {
            const v = s.probe?.video
            const a = s.probe?.audio
            const checking = (probe.isPending && probe.variables === s.id) || (s.health_status === 'unknown' && !s.last_checked_at)
            return (
              <tr key={s.id} className="h-[var(--row-h)] border-b border-border last:border-b-0 hover:bg-accent/40">
                <td className="max-w-[11rem] px-4 py-2 sm:max-w-80">
                  <p className="truncate font-medium">{s.name}</p>
                  <p className="truncate text-xs text-muted-foreground">{s.type === 'playlist' ? `${s.asset_ids?.length ?? 0} videos${s.options.loop ? ', looping' : ''}` : s.url || s.file_path}</p>
                </td>
                <td className="hidden px-4 text-muted-foreground lg:table-cell">{TYPE_LABEL[s.type]}</td>
                <td className="px-4">
                  {s.last_error && !checking ? (
                    <Tooltip>
                      <TooltipTrigger className="cursor-help"><HealthBadge status={s.health_status} /></TooltipTrigger>
                      <TooltipContent className="max-w-sm">{s.last_error}</TooltipContent>
                    </Tooltip>
                  ) : (
                    <HealthBadge status={s.health_status} checking={checking} />
                  )}
                </td>
                <td className="tabular hidden px-4 sm:table-cell">
                  {v ? <>{resolution(v.width, v.height)} <span className="text-muted-foreground">{v.fps} fps, {v.codec}</span></> : '—'}
                </td>
                <td className="tabular hidden px-4 lg:table-cell">
                  {a ? <>{a.codec} <span className="text-muted-foreground">{a.sample_rate / 1000} kHz{a.channels === 2 ? ' stereo' : a.channels === 1 ? ' mono' : ''}</span></> : s.probe ? <span className="text-status-warn">No audio</span> : '—'}
                </td>
                <td className="hidden px-4 text-muted-foreground lg:table-cell">
                  {timeAgo(s.last_checked_at)}
                  {s.probe?.bit_rate_kbps ? <span className="block text-xs">{formatBitrate(s.probe.bit_rate_kbps)}</span> : null}
                </td>
                <td className="px-2 text-right whitespace-nowrap">
                  <Button variant="ghost" size="icon-sm" aria-label={`Play ${s.name}`} title="Play" onClick={() => setPlaying(s)}><Play /></Button>
                  <DropdownMenu>
                    <DropdownMenuTrigger asChild>
                      <Button variant="ghost" size="icon-sm" aria-label={`Actions for ${s.name}`}><MoreHorizontal /></Button>
                    </DropdownMenuTrigger>
                    <DropdownMenuContent align="end">
                      <DropdownMenuItem onSelect={() => probe.mutate(s.id, { onError: (e) => toast.error(e.message) })}>
                        <RefreshCw /> Check again
                      </DropdownMenuItem>
                      {canManage && <DropdownMenuItem onSelect={() => onEdit(s)}>Edit</DropdownMenuItem>}
                      {canManage && (
                        <ConfirmDialog
                          trigger={<DropdownMenuItem onSelect={(e) => e.preventDefault()} className="text-status-fail">Delete</DropdownMenuItem>}
                          title={`Delete ${s.name}?`}
                          description="Broadcasts using this source must be changed first. This can't be undone."
                          confirmLabel="Delete source"
                          destructive
                          onConfirm={() => del.mutate(s.id, {
                            onSuccess: () => toast.success('Source deleted'),
                            onError: (e) => toast.error(e.message),
                          })}
                        />
                      )}
                    </DropdownMenuContent>
                  </DropdownMenu>
                </td>
              </tr>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}

export function TableSkeleton({ rows = 4 }: { rows?: number }) {
  return (
    <div className="space-y-2 rounded-lg border border-border bg-surface p-4">
      {Array.from({ length: rows }).map((_, i) => <Skeleton key={i} className="h-9 w-full" />)}
    </div>
  )
}
