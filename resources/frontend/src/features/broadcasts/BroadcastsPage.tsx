import { Copy, MoreHorizontal, Plus, Radio, RotateCcw } from 'lucide-react'
import { useState } from 'react'
import { Link, useNavigate } from 'react-router'
import { toast } from 'sonner'
import { ConfirmDialog } from '@/components/ConfirmDialog'
import { EmptyState } from '@/components/EmptyState'
import { Page, PageHeader } from '@/components/PageHeader'
import { StatusDot } from '@/components/StatusDot'
import { Button } from '@/components/ui/button'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { useCan } from '@/features/auth/api'
import { platformLabel } from '@/features/destinations/api'
import { TableSkeleton } from '@/features/sources/SourcesPage'
import { useNow } from '@/hooks/use-realtime'
import { formatBitrate, formatDuration, timeMs } from '@/lib/format'
import { useServers } from '@/features/servers/api'
import { useLive } from '@/stores/live'
import type { Broadcast } from '@/types/api'
import { isActive, useBroadcastAction, useBroadcasts, useDeleteBroadcast } from './api'
import { BroadcastControls } from './BroadcastActions'
import { BroadcastDialog } from './BroadcastDialog'

export function BroadcastsPage() {
  const { data, isPending, isError, refetch } = useBroadcasts()
  const canManage = useCan('broadcasts.manage')
  const [open, setOpen] = useState(false)

  return (
    <>
      <PageHeader
        title="Broadcasts"
        description="Each broadcast takes one source, encodes it once, and sends it to its destinations."
        actions={canManage && <Button onClick={() => setOpen(true)}><Plus /> New broadcast</Button>}
      />
      <Page>
        {isPending ? <TableSkeleton /> : isError ? (
          <EmptyState icon={Radio} title="Couldn't load broadcasts" description="The server didn't respond. Check that Streamly is running.">
            <Button variant="outline" size="sm" onClick={() => refetch()}>Try again</Button>
          </EmptyState>
        ) : data.length === 0 ? (
          <EmptyState icon={Radio} title="No broadcasts yet" description="Create a broadcast to pick a source, its destinations and an output profile. You can go live right after.">
            {canManage && <Button size="sm" onClick={() => setOpen(true)}><Plus /> New broadcast</Button>}
          </EmptyState>
        ) : (
          <BroadcastTable broadcasts={data} canManage={canManage} />
        )}
      </Page>
      <BroadcastDialog open={open} onOpenChange={setOpen} />
    </>
  )
}

function BroadcastTable({ broadcasts, canManage }: { broadcasts: Broadcast[]; canManage: boolean }) {
  const now = useNow()
  const live = useLive((s) => s.progress)
  const action = useBroadcastAction()
  const del = useDeleteBroadcast()
  const navigate = useNavigate()
  const servers = useServers().data
  const local = servers?.find((x) => x.kind === 'local')
  // Name the server only when there is more than one to choose from.
  const serverName = (b: Broadcast) => !servers || servers.length < 2 ? '' : (servers.find((x) => x.id === b.server_id) ?? local)?.name ?? ''
  return (
    <div className="overflow-x-auto rounded-lg border border-border bg-surface">
      <table className="table-cards w-full text-[0.8125rem] sm:min-w-[34rem]">
        <thead>
          <tr className="border-b border-border text-left text-xs text-muted-foreground">
            <th className="px-4 py-2.5 font-medium">Broadcast</th>
            <th className="px-4 py-2.5 font-medium">Status</th>
            <th className="hidden px-4 py-2.5 font-medium xl:table-cell">Source</th>
            <th className="hidden px-4 py-2.5 font-medium lg:table-cell">Destinations</th>
            <th className="hidden px-4 py-2.5 text-right font-medium md:table-cell">Bitrate</th>
            <th className="hidden px-4 py-2.5 text-right font-medium sm:table-cell">On air</th>
            <th className="px-4 py-2.5" />
          </tr>
        </thead>
        <tbody>
          {broadcasts.map((b) => {
            const p = live[b.id]
            const showLive = b.status === 'live' && p && p.runId === b.current_run?.id
            const liveAt = timeMs(b.current_run?.live_at)
            const primary = b.sources.find((s) => s.role === 'primary')
            return (
              <tr key={b.id} className="h-[var(--row-h)] border-b border-border last:border-b-0 hover:bg-accent/40">
                <td className="max-w-[12rem] px-4 py-2 sm:max-w-72">
                  <Link to={`/broadcasts/${b.id}`} className="block truncate font-medium hover:text-brand focus-visible:text-brand focus-visible:outline-none">{b.name}</Link>
                  <p className="truncate text-xs text-muted-foreground" title={b.description || undefined}>
                    {[serverName(b) && `on ${serverName(b)}`, b.description || b.encoding_profile?.name].filter(Boolean).join(' · ')}
                  </p>
                </td>
                <td className="px-4">
                  <StatusDot status={b.status} />
                  {b.status === 'reconnecting' && b.current_run && <span className="ml-1 text-xs text-muted-foreground">attempt {b.current_run.attempt}</span>}
                </td>
                <td className="hidden max-w-48 truncate px-4 text-muted-foreground xl:table-cell">{primary?.source.name ?? '—'}</td>
                <td className="hidden max-w-56 truncate px-4 text-muted-foreground lg:table-cell">
                  {b.destinations.map((d) => d.destination.name || platformLabel(d.destination.platform)).join(', ') || '—'}
                </td>
                <td className="tabular hidden px-4 text-right md:table-cell">{showLive ? formatBitrate(p.bitrate_kbps) : '—'}</td>
                <td className="tabular hidden px-4 text-right sm:table-cell">{b.status === 'live' && liveAt ? formatDuration(now - liveAt) : '—'}</td>
                <td className="px-3">
                  <div className="flex items-center justify-end gap-1">
                    <BroadcastControls broadcast={b} size="sm" compact />
                    {canManage && (
                      <DropdownMenu>
                        <DropdownMenuTrigger asChild><Button variant="ghost" size="icon-sm" aria-label={`More actions for ${b.name}`}><MoreHorizontal /></Button></DropdownMenuTrigger>
                        <DropdownMenuContent align="end">
                          <DropdownMenuItem onSelect={() => navigate(`/broadcasts/${b.id}`)}>Open</DropdownMenuItem>
                          {isActive(b.status) && b.status !== 'stopping' && (
                            <DropdownMenuItem onSelect={() => action.mutate({ id: b.id, action: 'restart' }, {
                              onSuccess: () => toast.success(`Restarting ${b.name}`), onError: (e) => toast.error(e.message),
                            })}><RotateCcw /> Restart</DropdownMenuItem>
                          )}
                          <DropdownMenuItem onSelect={() => action.mutate({ id: b.id, action: 'duplicate' }, {
                            onSuccess: () => toast.success(`Duplicated ${b.name}`), onError: (e) => toast.error(e.message),
                          })}><Copy /> Duplicate</DropdownMenuItem>
                          <ConfirmDialog
                            trigger={<DropdownMenuItem disabled={isActive(b.status)} onSelect={(e) => e.preventDefault()} className="text-status-fail">Delete</DropdownMenuItem>}
                            title={`Delete ${b.name}?`}
                            description="Its run history and logs are deleted too. Sources and destinations are kept."
                            confirmLabel="Delete broadcast"
                            destructive
                            onConfirm={() => del.mutate(b.id, { onSuccess: () => toast.success('Broadcast deleted'), onError: (e) => toast.error(e.message) })}
                          />
                        </DropdownMenuContent>
                      </DropdownMenu>
                    )}
                  </div>
                </td>
              </tr>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}
