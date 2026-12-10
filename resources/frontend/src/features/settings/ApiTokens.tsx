import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Check, Copy, KeyRound, Loader2, Plus } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { ConfirmDialog } from '@/components/ConfirmDialog'
import { EmptyState } from '@/components/EmptyState'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { api } from '@/lib/api'
import { parseTime, timeAgo } from '@/lib/format'

interface ApiToken {
  id: string
  name: string
  prefix: string
  abilities: string[]
  last_used_at: string | null
  expires_at: string | null
  revoked_at: string | null
  created_at: string
}

type Scope = 'full' | 'control' | 'read'

const SCOPES: { value: Scope; label: string; hint: string }[] = [
  { value: 'control', label: 'Control broadcasts', hint: 'See everything and start, stop or restart broadcasts. Good for a bot.' },
  { value: 'read', label: 'Read only', hint: 'See broadcasts, sources, destinations and statistics. Changes nothing.' },
  { value: 'full', label: 'Full access', hint: 'Everything you can do in the panel, except managing tokens and accounts.' },
]

function scopeOf(abilities: string[]): string {
  if (abilities.includes('*')) return 'Full access'
  if (abilities.includes('broadcasts.control') && !abilities.includes('broadcasts.manage')) return 'Control broadcasts'
  if (abilities.every((a) => a.endsWith('.view'))) return 'Read only'
  return `${abilities.length} permissions`
}

const fmtDate = (v: string) => parseTime(v).toLocaleDateString(undefined, { year: 'numeric', month: 'short', day: 'numeric' })

export function ApiTokens() {
  const qc = useQueryClient()
  const list = useQuery({ queryKey: ['api-tokens'], queryFn: () => api.get<ApiToken[]>('api-tokens') })
  const revoke = useMutation({
    mutationFn: (id: string) => api.delete(`api-tokens/${id}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['api-tokens'] }),
  })
  const [open, setOpen] = useState(false)
  const tokens = list.data ?? []

  return (
    <div className="max-w-4xl space-y-4">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <p className="max-w-[60ch] text-[0.8125rem] text-muted-foreground">
          Tokens let scripts, bots and other apps control Streamly through the API, as you, limited to what you choose.
          Send it as <code className="rounded bg-muted px-1 font-mono text-xs">Authorization: Bearer stly_…</code>.
          The full reference is in <code className="rounded bg-muted px-1 font-mono text-xs">docs/api/openapi.yaml</code>.
        </p>
        <Button onClick={() => setOpen(true)}><Plus /> New token</Button>
      </div>

      {list.isPending ? null : tokens.length === 0 ? (
        <EmptyState icon={KeyRound} title="No API tokens" description="Create one to control your broadcasts from a script, a bot or another app." />
      ) : (
        <div className="overflow-x-auto rounded-lg border border-border bg-surface">
          <table className="table-cards w-full text-[0.8125rem]">
            <thead>
              <tr className="border-b border-border text-left text-xs text-muted-foreground">
                <th className="px-4 py-2.5 font-medium">Name</th>
                <th className="hidden px-4 py-2.5 font-medium sm:table-cell">Access</th>
                <th className="hidden px-4 py-2.5 font-medium md:table-cell">Last used</th>
                <th className="hidden px-4 py-2.5 font-medium md:table-cell">Expires</th>
                <th className="w-24 px-4" />
              </tr>
            </thead>
            <tbody>
              {tokens.map((t) => {
                const expired = !!t.expires_at && parseTime(t.expires_at).getTime() < Date.now()
                return (
                  <tr key={t.id} className="border-b border-border last:border-b-0">
                    <td className="px-4 py-2.5">
                      <p className="font-medium">{t.name}</p>
                      <p className="font-mono text-xs text-muted-foreground">{t.prefix}…</p>
                      <p className="text-xs text-muted-foreground sm:hidden">{scopeOf(t.abilities)}</p>
                    </td>
                    <td className="hidden px-4 py-2.5 sm:table-cell">{scopeOf(t.abilities)}</td>
                    <td className="hidden px-4 py-2.5 text-muted-foreground md:table-cell">{t.last_used_at ? timeAgo(t.last_used_at) : 'Never'}</td>
                    <td className="hidden px-4 py-2.5 text-muted-foreground md:table-cell">{t.expires_at ? fmtDate(t.expires_at) : 'Never'}</td>
                    <td className="px-4 py-2.5 text-right">
                      {t.revoked_at ? <Badge variant="outline">Revoked</Badge> : expired ? <Badge variant="outline">Expired</Badge> : (
                        <ConfirmDialog
                          trigger={<Button variant="ghost" size="sm" className="text-status-fail">Revoke</Button>}
                          title={`Revoke ${t.name}?`}
                          description="Anything using this token stops working immediately. This can't be undone."
                          confirmLabel="Revoke token"
                          destructive
                          onConfirm={() => revoke.mutate(t.id, { onSuccess: () => toast.success('Token revoked'), onError: (e) => toast.error(e.message) })}
                        />
                      )}
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </div>
      )}
      <NewTokenDialog open={open} onOpenChange={setOpen} />
    </div>
  )
}

function NewTokenDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const qc = useQueryClient()
  const [name, setName] = useState('')
  const [scope, setScope] = useState<Scope>('control')
  const [days, setDays] = useState('0')
  const [secret, setSecret] = useState<string | null>(null)
  const [copied, setCopied] = useState(false)
  const create = useMutation({
    mutationFn: () => api.post<{ secret: string }>('api-tokens', { name, scope, expires_in_days: Number(days) }),
    onSuccess: (r) => { setSecret(r.secret); qc.invalidateQueries({ queryKey: ['api-tokens'] }) },
    onError: (e) => toast.error(e.message),
  })
  const close = (o: boolean) => {
    onOpenChange(o)
    if (!o) { setSecret(null); setName(''); setScope('control'); setDays('0'); setCopied(false) }
  }
  const copy = async () => {
    if (!secret) return
    await navigator.clipboard.writeText(secret)
    setCopied(true)
    toast.success('Token copied')
  }
  const origin = typeof window !== 'undefined' ? window.location.origin : ''

  return (
    <Dialog open={open} onOpenChange={close}>
      <DialogContent className="max-h-[92dvh] overflow-y-auto bg-popover sm:max-w-lg">
        {secret ? (
          <>
            <DialogHeader>
              <DialogTitle>Copy your token now</DialogTitle>
              <DialogDescription>It's shown only this once. Store it somewhere safe; if you lose it, revoke it and make a new one.</DialogDescription>
            </DialogHeader>
            <div className="flex gap-2">
              <Input readOnly value={secret} className="font-mono text-xs" onFocus={(e) => e.currentTarget.select()} aria-label="API token" />
              <Button variant="outline" size="icon" onClick={copy} aria-label="Copy token">{copied ? <Check /> : <Copy />}</Button>
            </div>
            <div className="space-y-1.5">
              <p className="text-xs text-muted-foreground">Try it:</p>
              <pre className="overflow-x-auto rounded-md bg-muted p-3 font-mono text-xs">{`curl -H "Authorization: Bearer ${secret.slice(0, 9)}…" \\\n  ${origin}/api/v1/broadcasts`}</pre>
            </div>
            <DialogFooter><Button onClick={() => close(false)}>Done</Button></DialogFooter>
          </>
        ) : (
          <>
            <DialogHeader>
              <DialogTitle>New API token</DialogTitle>
              <DialogDescription>The token acts as you, limited to the access you pick. It sees the same accounts you do.</DialogDescription>
            </DialogHeader>
            <form id="token-form" className="space-y-4" onSubmit={(e) => { e.preventDefault(); if (name.trim()) create.mutate() }}>
              <div className="space-y-1.5">
                <Label htmlFor="token-name">Name</Label>
                <Input id="token-name" placeholder="Telegram bot" value={name} onChange={(e) => setName(e.target.value)} maxLength={80} />
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="token-scope">Access</Label>
                <Select value={scope} onValueChange={(v) => setScope(v as Scope)}>
                  <SelectTrigger id="token-scope" className="w-full"><SelectValue /></SelectTrigger>
                  <SelectContent>{SCOPES.map((s) => <SelectItem key={s.value} value={s.value}>{s.label}</SelectItem>)}</SelectContent>
                </Select>
                <p className="text-xs text-muted-foreground">{SCOPES.find((s) => s.value === scope)?.hint}</p>
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="token-expiry">Expires</Label>
                <Select value={days} onValueChange={setDays}>
                  <SelectTrigger id="token-expiry" className="w-full"><SelectValue /></SelectTrigger>
                  <SelectContent>
                    <SelectItem value="0">Never</SelectItem>
                    <SelectItem value="30">In 30 days</SelectItem>
                    <SelectItem value="90">In 90 days</SelectItem>
                    <SelectItem value="365">In a year</SelectItem>
                  </SelectContent>
                </Select>
              </div>
            </form>
            <DialogFooter>
              <Button variant="outline" onClick={() => close(false)}>Cancel</Button>
              <Button type="submit" form="token-form" disabled={!name.trim() || create.isPending}>
                {create.isPending && <Loader2 className="animate-spin" />} Create token
              </Button>
            </DialogFooter>
          </>
        )}
      </DialogContent>
    </Dialog>
  )
}
