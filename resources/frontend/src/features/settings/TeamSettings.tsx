import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Loader2, MoreHorizontal, Plus, Users } from 'lucide-react'
import { useEffect, useState } from 'react'
import { toast } from 'sonner'
import { ConfirmDialog } from '@/components/ConfirmDialog'
import { EmptyState } from '@/components/EmptyState'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { useSession } from '@/features/auth/api'
import { api, ApiError } from '@/lib/api'
import { timeAgo } from '@/lib/format'
import type { Plan, Usage, User } from '@/types/api'

interface Member {
  user: User & { disabled_at: string | null }
  role: string
  is_holder: boolean
}
interface TeamRole { value: string; label: string; hint: string }
interface TeamData { members: Member[]; roles: TeamRole[]; account_name: string; usage: Usage; plan: Plan | null }

const key = ['team'] as const

function useTeam() {
  return useQuery({
    queryKey: key,
    queryFn: async (): Promise<TeamData> => {
      const res = await fetch('/api/v1/team', { credentials: 'same-origin' })
      const body = await res.json()
      if (!res.ok) throw new Error(body?.error?.message ?? 'Could not load the team')
      return { members: body.data, ...body.meta }
    },
  })
}

export function TeamSettings() {
  const { data, isPending } = useTeam()
  const me = useSession().data?.user.id
  const qc = useQueryClient()
  const remove = useMutation({
    mutationFn: (id: string) => api.delete(`team/${id}`),
    onSuccess: () => { toast.success('Member removed'); qc.invalidateQueries({ queryKey: key }) },
    onError: (e) => toast.error(e.message),
  })
  const [editing, setEditing] = useState<Member | null | undefined>(undefined)
  const roleName = (r: string) => (data?.roles.find((x) => x.value === r)?.label ?? (r === 'owner' ? 'Owner' : r === 'customer' ? 'Manager' : r))
  const max = data?.plan?.max_members ?? 0
  const full = max > 0 && (data?.usage.members ?? 0) >= max

  return (
    <div className="max-w-4xl space-y-3">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <p className="max-w-[60ch] text-sm text-muted-foreground">
          People you add sign in with their own email and password and share {data?.account_name ? <b className="font-medium text-foreground">{data.account_name}</b> : 'this account'}'s
          broadcasts, sources and media, within their role. Each one sets up their own alerts in Notifications and Telegram.
          {max > 0 && ` Your plan allows ${max} ${max === 1 ? 'member' : 'members'}.`}
        </p>
        <Button size="sm" onClick={() => setEditing(null)} disabled={full}><Plus /> Add member</Button>
      </div>
      {isPending ? null : !data || data.members.length <= 1 ? (
        <EmptyState icon={Users} title="Just you so far" description="Add a manager, an operator who runs broadcasts, or a viewer who only watches." />
      ) : (
        <div className="rounded-lg border border-border bg-surface">
          {data.members.map((m) => (
            <div key={m.user.id} className="flex flex-wrap items-center gap-x-4 gap-y-1 border-b border-border px-5 py-3 last:border-b-0">
              <div className="min-w-0 flex-1">
                <p className="truncate font-medium">{m.user.name}{m.user.id === me && <span className="text-muted-foreground"> (you)</span>}</p>
                <p className="truncate text-xs text-muted-foreground">{m.user.email}{m.user.last_login_at ? ` · last seen ${timeAgo(m.user.last_login_at)}` : ' · never signed in'}</p>
              </div>
              <Badge variant={m.is_holder ? 'secondary' : 'outline'}>{m.is_holder ? 'Account holder' : roleName(m.role)}</Badge>
              {m.user.disabled_at && <Badge variant="destructive">Disabled</Badge>}
              {!m.is_holder && m.user.id !== me ? (
                <DropdownMenu>
                  <DropdownMenuTrigger asChild><Button variant="ghost" size="icon-sm" aria-label={`Actions for ${m.user.name}`}><MoreHorizontal /></Button></DropdownMenuTrigger>
                  <DropdownMenuContent align="end">
                    <DropdownMenuItem onSelect={() => setEditing(m)}>Edit</DropdownMenuItem>
                    <ConfirmDialog
                      trigger={<DropdownMenuItem onSelect={(e) => e.preventDefault()} className="text-status-fail">Remove</DropdownMenuItem>}
                      title={`Remove ${m.user.name}?`}
                      description="They can't sign in any more; their API tokens and Telegram link stop working. The account's data stays."
                      confirmLabel="Remove member"
                      destructive
                      onConfirm={() => remove.mutate(m.user.id)}
                    />
                  </DropdownMenuContent>
                </DropdownMenu>
              ) : <span className="size-7" />}
            </div>
          ))}
        </div>
      )}
      {data && <MemberDialog member={editing} roles={data.roles} onClose={() => setEditing(undefined)} />}
    </div>
  )
}

function MemberDialog({ member, roles, onClose }: { member: Member | null | undefined; roles: TeamRole[]; onClose: () => void }) {
  const open = member !== undefined
  const qc = useQueryClient()
  const [v, setV] = useState({ name: '', email: '', password: '', role: '', disabled: false })
  useEffect(() => {
    if (!open) return
    setV({ name: member?.user.name ?? '', email: member?.user.email ?? '', password: '', role: member?.role ?? roles[roles.length > 1 ? 1 : 0]?.value ?? '', disabled: !!member?.user.disabled_at })
  }, [open, member, roles])
  const save = useMutation({
    mutationFn: () => {
      const body = { name: v.name, email: v.email, role: v.role, notes: '', ...(v.password ? { password: v.password } : {}), ...(member ? { disabled: v.disabled } : {}) }
      return member ? api.put(`team/${member.user.id}`, body) : api.post('team', body)
    },
    onSuccess: () => { toast.success(member ? 'Member saved' : 'Member added'); qc.invalidateQueries({ queryKey: key }); onClose() },
    onError: (e) => toast.error(e instanceof ApiError ? (Object.values(e.fields)[0]?.[0] ?? e.message) : e.message),
  })
  const set = (k: keyof typeof v) => (e: React.ChangeEvent<HTMLInputElement>) => setV({ ...v, [k]: e.target.value })
  return (
    <Dialog open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="bg-popover sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{member ? `Edit ${member.user.name}` : 'Add a team member'}</DialogTitle>
          <DialogDescription>Share the email and password with them; they can sign in right away.</DialogDescription>
        </DialogHeader>
        <form id="member-form" className="space-y-4" onSubmit={(e) => { e.preventDefault(); save.mutate() }}>
          <div className="grid gap-4 sm:grid-cols-2">
            <div className="space-y-1.5"><Label htmlFor="m-name">Name</Label><Input id="m-name" value={v.name} onChange={set('name')} /></div>
            <div className="space-y-1.5"><Label htmlFor="m-email">Email</Label><Input id="m-email" type="email" autoComplete="off" value={v.email} onChange={set('email')} /></div>
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="m-password">Password</Label>
            <Input id="m-password" type="password" autoComplete="new-password" value={v.password} onChange={set('password')}
              placeholder={member ? 'Leave empty to keep it' : 'At least 12 characters'} />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="m-role">Role</Label>
            <Select value={v.role} onValueChange={(role) => setV({ ...v, role })}>
              <SelectTrigger id="m-role" className="w-full"><SelectValue /></SelectTrigger>
              <SelectContent>{roles.map((r) => <SelectItem key={r.value} value={r.value}>{r.label}</SelectItem>)}</SelectContent>
            </Select>
            <p className="text-xs text-muted-foreground">{roles.find((r) => r.value === v.role)?.hint}</p>
          </div>
          {member && (
            <label className="flex items-center justify-between gap-4 rounded-md border border-border px-3 py-2.5 text-sm">
              <span>Disabled <span className="block text-xs text-muted-foreground">Signs them out until you turn it back on.</span></span>
              <Switch checked={v.disabled} onCheckedChange={(disabled) => setV({ ...v, disabled })} />
            </label>
          )}
        </form>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>Cancel</Button>
          <Button type="submit" form="member-form" disabled={save.isPending || !v.email.trim() || !v.role || (!member && v.password.length < 12)}>
            {save.isPending && <Loader2 className="animate-spin" />}{member ? 'Save' : 'Add member'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
