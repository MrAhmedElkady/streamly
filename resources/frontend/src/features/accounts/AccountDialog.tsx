import { zodResolver } from '@hookform/resolvers/zod'
import { Loader2 } from 'lucide-react'
import { useEffect } from 'react'
import { Controller, useForm } from 'react-hook-form'
import { toast } from 'sonner'
import { z } from 'zod'
import { applyServerErrors, FieldError } from '@/components/FieldError'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { ApiError } from '@/lib/api'
import type { AccountRole, AccountRow } from '@/types/api'
import { ROLES, roleLabel, usePlans, useSaveAccount } from './api'

const schema = z.object({
  name: z.string().trim().max(120),
  email: z.string().trim().email('Enter a valid email address.'),
  password: z.string(),
  role: z.enum(['customer', 'admin', 'operator', 'viewer', 'owner', 'team_operator', 'team_viewer']),
  plan_id: z.string(),
  expires_at: z.string(),
  disabled: z.boolean(),
  notes: z.string().max(2000),
})
type Values = z.infer<typeof schema>

const dateOnly = (v: string | null | undefined) => (v ? v.slice(0, 10) : '')

export function AccountDialog({ open, onOpenChange, account }: {
  open: boolean
  onOpenChange: (o: boolean) => void
  account?: AccountRow
}) {
  const plans = usePlans()
  const save = useSaveAccount(account?.user.id)
  const form = useForm<Values>({ resolver: zodResolver(schema) })
  const { errors } = form.formState
  const role = form.watch('role')

  useEffect(() => {
    if (!open) return
    form.reset({
      name: account?.user.name ?? '',
      email: account?.user.email ?? '',
      password: '',
      role: account?.role ?? 'customer',
      plan_id: account?.user.plan_id ?? '',
      expires_at: dateOnly(account?.user.expires_at),
      disabled: !!account?.user.disabled_at,
      notes: account?.user.notes ?? '',
    })
  }, [open, account, form])

  const onSubmit = form.handleSubmit((v) => {
    if (!account && v.password.length < 12) {
      form.setError('password', { message: 'Use at least 12 characters.' })
      return
    }
    save.mutate({
      name: v.name, email: v.email, role: v.role, notes: v.notes, disabled: v.disabled,
      plan_id: v.role === 'customer' && v.plan_id ? v.plan_id : null,
      ...(v.password ? { password: v.password } : {}),
      // New account with a plan and no date: the server sets now + the plan's length.
      ...(account || v.expires_at ? { expires_at: v.role === 'customer' ? v.expires_at : '' } : {}),
    }, {
      onSuccess: () => {
        toast.success(account ? 'Account saved' : 'Account created')
        onOpenChange(false)
      },
      onError: (err) => {
        if (err instanceof ApiError && applyServerErrors(err.fields, form.setError as never)) return
        toast.error(err.message)
      },
    })
  })

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[92dvh] overflow-y-auto bg-popover sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>{account ? `Edit ${account.user.name}` : 'New account'}</DialogTitle>
          <DialogDescription>Customers see only their own data. Staff roles see every account.</DialogDescription>
        </DialogHeader>
        <form id="account-form" onSubmit={onSubmit} noValidate className="space-y-4">
          <div className="grid gap-4 sm:grid-cols-2">
            <div className="space-y-1.5">
              <Label htmlFor="acc-name">Name</Label>
              <Input id="acc-name" aria-invalid={!!errors.name} {...form.register('name')} />
              <FieldError message={errors.name?.message} />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="acc-email">Email</Label>
              <Input id="acc-email" type="email" autoComplete="off" aria-invalid={!!errors.email} {...form.register('email')} />
              <FieldError message={errors.email?.message} />
            </div>
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="acc-password">Password</Label>
            <Input id="acc-password" type="password" autoComplete="new-password"
              placeholder={account ? 'Leave empty to keep the current password' : 'At least 12 characters'}
              aria-invalid={!!errors.password} {...form.register('password')} />
            <FieldError message={errors.password?.message} />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="acc-role">Role</Label>
            <Controller control={form.control} name="role" render={({ field }) => (
              <Select value={field.value} onValueChange={(v) => field.onChange(v as AccountRole)}>
                <SelectTrigger id="acc-role" className="w-full"><SelectValue /></SelectTrigger>
                <SelectContent>
                  {ROLES.map((r) => <SelectItem key={r.value} value={r.value}>{r.label}</SelectItem>)}
                  {account?.role.startsWith('team_') && <SelectItem value={account.role}>{roleLabel(account.role)}</SelectItem>}
                </SelectContent>
              </Select>
            )} />
            <p className="text-xs text-muted-foreground">{ROLES.find((r) => r.value === role)?.hint}</p>
          </div>
          {role === 'customer' && (
            <div className="grid gap-4 sm:grid-cols-2">
              <div className="space-y-1.5">
                <Label htmlFor="acc-plan">Plan</Label>
                <Controller control={form.control} name="plan_id" render={({ field }) => (
                  <Select value={field.value || 'none'} onValueChange={(v) => field.onChange(v === 'none' ? '' : v)}>
                    <SelectTrigger id="acc-plan" className="w-full"><SelectValue /></SelectTrigger>
                    <SelectContent>
                      <SelectItem value="none">No plan (unlimited)</SelectItem>
                      {(plans.data ?? []).map((p) => <SelectItem key={p.id} value={p.id}>{p.name}</SelectItem>)}
                    </SelectContent>
                  </Select>
                )} />
                <FieldError message={errors.plan_id?.message} />
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="acc-expires">Expires on</Label>
                <Input id="acc-expires" type="date" aria-invalid={!!errors.expires_at} {...form.register('expires_at')} />
                <p className="text-xs text-muted-foreground">{account ? 'Empty: never expires.' : 'Empty: from the plan’s length.'}</p>
                <FieldError message={errors.expires_at?.message} />
              </div>
            </div>
          )}
          <div className="space-y-1.5">
            <Label htmlFor="acc-notes">Notes</Label>
            <Textarea id="acc-notes" rows={2} placeholder="Only staff see this." {...form.register('notes')} />
          </div>
          {account && (
            <label className="flex items-center justify-between gap-4 rounded-md border border-border px-3 py-2.5">
              <span>
                <span className="block font-medium">Disabled</span>
                <span className="block text-xs text-muted-foreground">Signs them out and stops their broadcasts.</span>
              </span>
              <Controller control={form.control} name="disabled" render={({ field }) => (
                <Switch checked={field.value} onCheckedChange={field.onChange} aria-label="Disabled" />
              )} />
            </label>
          )}
        </form>
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>Cancel</Button>
          <Button type="submit" form="account-form" disabled={save.isPending}>
            {save.isPending && <Loader2 className="animate-spin" />}
            {account ? 'Save account' : 'Create account'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
