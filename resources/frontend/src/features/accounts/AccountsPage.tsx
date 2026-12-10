import { CalendarPlus, MoreHorizontal, Package, Plus, Users } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { ConfirmDialog } from '@/components/ConfirmDialog'
import { EmptyState } from '@/components/EmptyState'
import { Page, PageHeader } from '@/components/PageHeader'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { useSession } from '@/features/auth/api'
import { TableSkeleton } from '@/features/sources/SourcesPage'
import { parseTime } from '@/lib/format'
import { cn } from '@/lib/utils'
import type { AccountRow, Plan } from '@/types/api'
import { AccountDialog } from './AccountDialog'
import { bytes, limit, roleLabel, useAccounts, useDeleteAccount, useDeletePlan, usePlans, useRenewAccount } from './api'
import { PlanDialog } from './PlanDialog'

export function AccountsPage() {
  const [tab, setTab] = useState('accounts')
  const [accountOpen, setAccountOpen] = useState(false)
  const [editing, setEditing] = useState<AccountRow | undefined>()
  const [planOpen, setPlanOpen] = useState(false)
  const [editingPlan, setEditingPlan] = useState<Plan | undefined>()

  return (
    <>
      <PageHeader
        title="Accounts"
        description="Your account is #1. Customer accounts see only their own sources, destinations and broadcasts, within their plan."
        actions={tab === 'plans'
          ? <Button onClick={() => { setEditingPlan(undefined); setPlanOpen(true) }}><Plus /> New plan</Button>
          : <Button onClick={() => { setEditing(undefined); setAccountOpen(true) }}><Plus /> New account</Button>}
      />
      <Page>
        <Tabs value={tab} onValueChange={setTab} className="gap-5">
          <TabsList>
            <TabsTrigger value="accounts">Accounts</TabsTrigger>
            <TabsTrigger value="plans">Plans</TabsTrigger>
          </TabsList>
          <TabsContent value="accounts">
            <AccountsTable onEdit={(a) => { setEditing(a); setAccountOpen(true) }} onNew={() => { setEditing(undefined); setAccountOpen(true) }} />
          </TabsContent>
          <TabsContent value="plans">
            <PlansTable onEdit={(p) => { setEditingPlan(p); setPlanOpen(true) }} onNew={() => { setEditingPlan(undefined); setPlanOpen(true) }} />
          </TabsContent>
        </Tabs>
      </Page>
      <AccountDialog open={accountOpen} onOpenChange={setAccountOpen} account={editing} />
      <PlanDialog open={planOpen} onOpenChange={setPlanOpen} plan={editingPlan} />
    </>
  )
}

function expiry(a: AccountRow) {
  if (!a.user.expires_at) return { text: 'Never', tone: 'text-muted-foreground' }
  const t = parseTime(a.user.expires_at)
  const days = Math.ceil((t.getTime() - Date.now()) / 86_400_000)
  const text = t.toLocaleDateString(undefined, { year: 'numeric', month: 'short', day: 'numeric' })
  if (days < 0) return { text: `Expired ${text}`, tone: 'text-status-fail' }
  if (days <= 7) return { text: `${text} (${days}d)`, tone: 'text-status-warn' }
  return { text, tone: '' }
}

function AccountsTable({ onEdit, onNew }: { onEdit: (a: AccountRow) => void; onNew: () => void }) {
  const { data, isPending, isError, refetch } = useAccounts()
  const me = useSession().data?.user.id
  const renew = useRenewAccount()
  const del = useDeleteAccount()

  if (isPending) return <TableSkeleton />
  if (isError) {
    return (
      <EmptyState icon={Users} title="Couldn't load accounts" description="The server didn't respond.">
        <Button variant="outline" size="sm" onClick={() => refetch()}>Try again</Button>
      </EmptyState>
    )
  }
  if (data.length <= 1) {
    return (
      <EmptyState icon={Users} title="Only your account so far" description="Create customer accounts with a plan, or staff accounts that help you run every broadcast.">
        <Button size="sm" onClick={onNew}><Plus /> New account</Button>
      </EmptyState>
    )
  }
  return (
    <div className="overflow-x-auto rounded-lg border border-border bg-surface">
      <table className="table-cards w-full text-[0.8125rem]">
        <thead>
          <tr className="border-b border-border text-left text-xs text-muted-foreground">
            <th className="hidden w-10 px-4 py-2.5 font-medium sm:table-cell">#</th>
            <th className="px-4 py-2.5 font-medium">Account</th>
            <th className="hidden px-4 py-2.5 font-medium sm:table-cell">Role / plan</th>
            <th className="hidden px-4 py-2.5 font-medium md:table-cell">Expires</th>
            <th className="hidden px-4 py-2.5 font-medium lg:table-cell">Using</th>
            <th className="w-12 px-2" />
          </tr>
        </thead>
        <tbody>
          {data.map((a, i) => {
            const exp = expiry(a)
            const p = a.user.plan
            return (
              <tr key={a.user.id} className={cn('border-b border-border last:border-b-0 hover:bg-accent/40', a.user.disabled_at && 'opacity-60')}>
                <td className="hidden px-4 py-2.5 tabular text-muted-foreground sm:table-cell">{i + 1}</td>
                <td className="max-w-[14rem] px-4 py-2.5">
                  <p className="truncate font-medium">{a.user.name}{a.user.id === me && <span className="text-muted-foreground"> (you)</span>}</p>
                  <p className="truncate text-xs text-muted-foreground">{a.user.email}</p>
                  {a.team_of && <p className="truncate text-xs text-subtle-foreground">Team of {a.team_of}</p>}
                  {/* On phones the other columns are hidden: show the essentials here. */}
                  <p className="mt-1 text-xs sm:hidden">{roleLabel(a.role)}{p ? ` · ${p.name}` : ''} · <span className={exp.tone}>{exp.text}</span></p>
                </td>
                <td className="hidden px-4 py-2.5 sm:table-cell">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <Badge variant={a.role === 'customer' ? 'secondary' : 'outline'}>{roleLabel(a.role)}</Badge>
                    {a.user.disabled_at && <Badge variant="destructive">Disabled</Badge>}
                  </div>
                  {a.role === 'customer' && <p className="mt-1 text-xs text-muted-foreground">{p?.name ?? 'No plan'}</p>}
                </td>
                <td className={cn('hidden px-4 py-2.5 md:table-cell', exp.tone)}>{a.role === 'customer' ? exp.text : '—'}</td>
                <td className="hidden px-4 py-2.5 text-xs text-muted-foreground lg:table-cell">
                  {a.team_of ? `Uses ${a.team_of}'s account` : <>{a.usage.live_broadcasts}{p?.max_live_broadcasts ? `/${p.max_live_broadcasts}` : ''} live ·{' '}
                  {a.usage.sources}{p?.max_sources ? `/${p.max_sources}` : ''} sources ·{' '}
                  {a.usage.destinations}{p?.max_destinations ? `/${p.max_destinations}` : ''} destinations ·{' '}
                  {bytes(a.usage.storage_bytes)}{p?.max_storage_mb ? ` of ${limit(p.max_storage_mb, ' MB')}` : ''}
                  {a.usage.members > 0 ? ` · ${a.usage.members} in team` : ''}</>}
                </td>
                <td className="px-2 text-right">
                  <DropdownMenu>
                    <DropdownMenuTrigger asChild>
                      <Button variant="ghost" size="icon-sm" aria-label={`Actions for ${a.user.name}`}><MoreHorizontal /></Button>
                    </DropdownMenuTrigger>
                    <DropdownMenuContent align="end">
                      <DropdownMenuItem onSelect={() => onEdit(a)}>Edit</DropdownMenuItem>
                      {a.role === 'customer' && (
                        <DropdownMenuItem
                          disabled={!p?.duration_days || renew.isPending}
                          onSelect={() => renew.mutate({ id: a.user.id }, {
                            onSuccess: (r) => toast.success(`Renewed until ${parseTime(r.expires_at).toLocaleDateString()}`),
                            onError: (e) => toast.error(e.message),
                          })}
                        >
                          <CalendarPlus /> Renew {p?.duration_days ? `${p.duration_days} days` : ''}
                        </DropdownMenuItem>
                      )}
                      {a.user.id !== me && (
                        <ConfirmDialog
                          trigger={<DropdownMenuItem onSelect={(e) => e.preventDefault()} className="text-status-fail">Delete</DropdownMenuItem>}
                          title={`Delete ${a.user.name}?`}
                          description="They can no longer sign in and their broadcasts stop. Their sources, destinations and media are kept."
                          confirmLabel="Delete account"
                          destructive
                          onConfirm={() => del.mutate(a.user.id, { onSuccess: () => toast.success('Account deleted'), onError: (e) => toast.error(e.message) })}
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

function PlansTable({ onEdit, onNew }: { onEdit: (p: Plan) => void; onNew: () => void }) {
  const { data, isPending } = usePlans()
  const del = useDeletePlan()
  if (isPending) return <TableSkeleton />
  if (!data?.length) {
    return (
      <EmptyState icon={Package} title="No plans yet" description="A plan sets how many broadcasts, sources and destinations a customer gets, their storage, top quality and period.">
        <Button size="sm" onClick={onNew}><Plus /> New plan</Button>
      </EmptyState>
    )
  }
  return (
    <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
      {data.map((p) => (
        <div key={p.id} className="flex flex-col rounded-lg border border-border bg-surface p-4">
          <div className="flex items-start justify-between gap-2">
            <div className="min-w-0">
              <p className="truncate font-semibold">{p.name}</p>
              {p.description && <p className="text-xs text-muted-foreground">{p.description}</p>}
            </div>
            <DropdownMenu>
              <DropdownMenuTrigger asChild><Button variant="ghost" size="icon-sm" aria-label={`Actions for ${p.name}`}><MoreHorizontal /></Button></DropdownMenuTrigger>
              <DropdownMenuContent align="end">
                <DropdownMenuItem onSelect={() => onEdit(p)}>Edit</DropdownMenuItem>
                <ConfirmDialog
                  trigger={<DropdownMenuItem onSelect={(e) => e.preventDefault()} className="text-status-fail">Delete</DropdownMenuItem>}
                  title={`Delete ${p.name}?`}
                  description="Only plans no account uses can be deleted."
                  confirmLabel="Delete plan"
                  destructive
                  onConfirm={() => del.mutate(p.id, { onSuccess: () => toast.success('Plan deleted'), onError: (e) => toast.error(e.message) })}
                />
              </DropdownMenuContent>
            </DropdownMenu>
          </div>
          <dl className="mt-3 grid grid-cols-2 gap-x-4 gap-y-1.5 text-xs">
            <Limit label="On air at once" value={limit(p.max_live_broadcasts)} />
            <Limit label="Broadcasts" value={limit(p.max_broadcasts)} />
            <Limit label="Sources" value={limit(p.max_sources)} />
            <Limit label="Destinations" value={limit(p.max_destinations)} />
            <Limit label="Team members" value={limit(p.max_members)} />
            <Limit label="Storage" value={limit(p.max_storage_mb, ' MB')} />
            <Limit label="Top quality" value={limit(p.max_height, 'p')} />
            <Limit label="Top bitrate" value={limit(p.max_bitrate_kbps, ' kb/s')} />
            <Limit label="Period" value={p.duration_days ? `${p.duration_days} days` : 'No expiry'} />
          </dl>
        </div>
      ))}
    </div>
  )
}

function Limit({ label, value }: { label: string; value: string }) {
  return (
    <div className="contents">
      <dt className="text-muted-foreground">{label}</dt>
      <dd className="text-right tabular">{value}</dd>
    </div>
  )
}
