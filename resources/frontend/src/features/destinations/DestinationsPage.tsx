import { History, KeyRound, MoreHorizontal, Plus, Send, Zap } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { ConfirmDialog } from '@/components/ConfirmDialog'
import { EmptyState } from '@/components/EmptyState'
import { HealthBadge } from '@/components/HealthBadge'
import { Page, PageHeader } from '@/components/PageHeader'
import { Button } from '@/components/ui/button'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { Switch } from '@/components/ui/switch'
import { useCan } from '@/features/auth/api'
import { TableSkeleton } from '@/features/sources/SourcesPage'
import type { Destination } from '@/types/api'
import { platformLabel, useDeleteDestination, useDestinations, useSaveDestination, useTestDestination } from './api'
import { DestinationDialog } from './DestinationDialog'
import { DestinationHistorySheet } from './DestinationHistorySheet'

export function DestinationsPage() {
  const { data, isPending, isError, refetch } = useDestinations()
  const canManage = useCan('destinations.manage')
  const [editing, setEditing] = useState<Destination | undefined>()
  const [open, setOpen] = useState(false)
  const [historyFor, setHistoryFor] = useState<Destination | undefined>()
  const openNew = () => { setEditing(undefined); setOpen(true) }

  return (
    <>
      <PageHeader
        title="Destinations"
        description="Where broadcasts go: Telegram, YouTube, or any RTMP server. One broadcast can go to several."
        actions={canManage && <Button onClick={openNew}><Plus /> Add destination</Button>}
      />
      <Page>
        {isPending ? <TableSkeleton /> : isError ? (
          <EmptyState icon={Send} title="Couldn't load destinations" description="The server didn't respond. Check that Streamly is running.">
            <Button variant="outline" size="sm" onClick={() => refetch()}>Try again</Button>
          </EmptyState>
        ) : data.length === 0 ? (
          <EmptyState icon={Send} title="No destinations yet" description="Add the server URL and stream key from Telegram, YouTube or your own RTMP server.">
            {canManage && <Button size="sm" onClick={openNew}><Plus /> Add destination</Button>}
          </EmptyState>
        ) : (
          <div className="overflow-x-auto rounded-lg border border-border bg-surface">
            <table className="table-cards w-full text-[0.8125rem] sm:min-w-[32rem]">
              <thead>
                <tr className="border-b border-border text-left text-xs text-muted-foreground">
                  <th className="px-4 py-2.5 font-medium">Name</th>
                  <th className="hidden px-4 py-2.5 font-medium sm:table-cell">Platform</th>
                  <th className="hidden px-4 py-2.5 font-medium lg:table-cell">Server</th>
                  <th className="px-4 py-2.5 font-medium">Status</th>
                  <th className="hidden px-4 py-2.5 font-medium md:table-cell">Stream key</th>
                  <th className="px-4 py-2.5 font-medium">Enabled</th>
                  <th className="w-12 px-2" />
                </tr>
              </thead>
              <tbody>
                {data.map((d) => (
                  <DestinationRow key={d.id} d={d} canManage={canManage} onEdit={() => { setEditing(d); setOpen(true) }} onHistory={() => setHistoryFor(d)} />
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Page>
      <DestinationDialog open={open} onOpenChange={setOpen} destination={editing} />
      <DestinationHistorySheet destination={historyFor && data?.find((d) => d.id === historyFor.id)} onOpenChange={(o) => !o && setHistoryFor(undefined)} />
    </>
  )
}

function DestinationRow({ d, canManage, onEdit, onHistory }: { d: Destination; canManage: boolean; onEdit: () => void; onHistory: () => void }) {
  const save = useSaveDestination(d.id)
  const del = useDeleteDestination()
  const test = useTestDestination()
  const runTest = () => {
    const id = toast.loading(`Sending a test pattern to ${d.name}…`)
    test.mutate(d.id, {
      onSuccess: (r) => (r.ok ? toast.success(r.message, { id }) : toast.error(`Test failed: ${r.message}`, { id })),
      onError: (e) => toast.error(e.message, { id }),
    })
  }
  return (
    <tr className="h-[var(--row-h)] border-b border-border last:border-b-0 hover:bg-accent/40">
      <td className="max-w-[10rem] truncate px-4 font-medium sm:max-w-none">{d.name}</td>
      <td className="hidden px-4 text-muted-foreground sm:table-cell">{platformLabel(d.platform)}</td>
      <td className="hidden max-w-72 truncate px-4 text-muted-foreground lg:table-cell">{d.rtmp_url}</td>
      <td className="px-4"><HealthBadge status={d.health_status} checking={test.isPending} /></td>
      <td className="hidden px-4 md:table-cell">
        {d.has_stream_key ? (
          <span className="inline-flex items-center gap-1.5 tabular"><KeyRound className="size-3.5 text-muted-foreground" />{d.stream_key_hint}</span>
        ) : <span className="text-muted-foreground">None</span>}
      </td>
      <td className="px-4">
        <Switch
          checked={d.enabled}
          disabled={!canManage || save.isPending}
          aria-label={`${d.enabled ? 'Disable' : 'Enable'} ${d.name}`}
          onCheckedChange={(enabled) => save.mutate({ name: d.name, platform: d.platform, rtmp_url: d.rtmp_url, enabled },
            { onError: (e) => toast.error(e.message) })}
        />
      </td>
      <td className="px-2 text-right">
        <DropdownMenu>
          <DropdownMenuTrigger asChild><Button variant="ghost" size="icon-sm" aria-label={`Actions for ${d.name}`}><MoreHorizontal /></Button></DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            <DropdownMenuItem onSelect={onHistory}><History /> History</DropdownMenuItem>
            {canManage && (
              <ConfirmDialog
                trigger={<DropdownMenuItem disabled={test.isPending} onSelect={(e) => e.preventDefault()}><Zap /> Send test</DropdownMenuItem>}
                title={`Send a test to ${d.name}?`}
                description="Streamly broadcasts a 5-second test pattern with a tone to this destination. On a real platform it goes live publicly for those seconds."
                confirmLabel="Send test"
                onConfirm={runTest}
              />
            )}
            {canManage && <DropdownMenuItem onSelect={onEdit}>Edit</DropdownMenuItem>}
            {canManage && (
              <ConfirmDialog
                trigger={<DropdownMenuItem onSelect={(e) => e.preventDefault()} className="text-status-fail">Delete</DropdownMenuItem>}
                title={`Delete ${d.name}?`}
                description="The stored stream key is deleted too. Broadcasts using this destination must be changed first."
                confirmLabel="Delete destination"
                destructive
                onConfirm={() => del.mutate(d.id, { onSuccess: () => toast.success('Destination deleted'), onError: (e) => toast.error(e.message) })}
              />
            )}
          </DropdownMenuContent>
        </DropdownMenu>
      </td>
    </tr>
  )
}
