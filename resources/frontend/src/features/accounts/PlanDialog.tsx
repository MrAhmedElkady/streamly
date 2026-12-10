import { Loader2 } from 'lucide-react'
import { useEffect } from 'react'
import { useForm } from 'react-hook-form'
import { toast } from 'sonner'
import { applyServerErrors, FieldError } from '@/components/FieldError'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ApiError } from '@/lib/api'
import type { Plan } from '@/types/api'
import { type PlanPayload, useSavePlan } from './api'

const LIMITS: { key: keyof PlanPayload; label: string; unit: string }[] = [
  { key: 'max_live_broadcasts', label: 'Broadcasts on air at once', unit: '' },
  { key: 'max_broadcasts', label: 'Saved broadcasts', unit: '' },
  { key: 'max_sources', label: 'Sources', unit: '' },
  { key: 'max_destinations', label: 'Destinations', unit: '' },
  { key: 'max_members', label: 'Team members', unit: '' },
  { key: 'max_storage_mb', label: 'Media storage', unit: 'MB' },
  { key: 'max_height', label: 'Highest quality', unit: 'p' },
  { key: 'max_bitrate_kbps', label: 'Highest video bitrate', unit: 'kb/s' },
  { key: 'duration_days', label: 'Length of a period', unit: 'days' },
]

const EMPTY: PlanPayload = {
  name: '', description: '', max_live_broadcasts: 1, max_broadcasts: 0, max_members: 0, max_sources: 0, max_destinations: 0,
  max_storage_mb: 0, max_height: 1080, max_bitrate_kbps: 0, duration_days: 30,
}

export function PlanDialog({ open, onOpenChange, plan }: { open: boolean; onOpenChange: (o: boolean) => void; plan?: Plan }) {
  const save = useSavePlan(plan?.id)
  const form = useForm<PlanPayload>()
  const { errors } = form.formState

  useEffect(() => {
    if (open) form.reset(plan ? { ...plan } : EMPTY)
  }, [open, plan, form])

  const onSubmit = form.handleSubmit((v) => {
    const payload = { ...v }
    for (const l of LIMITS) (payload[l.key] as number) = Math.max(0, Number(v[l.key]) || 0)
    save.mutate(payload, {
      onSuccess: () => { toast.success(plan ? 'Plan saved' : 'Plan created'); onOpenChange(false) },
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
          <DialogTitle>{plan ? `Edit ${plan.name}` : 'New plan'}</DialogTitle>
          <DialogDescription>Limits for customer accounts. 0 means unlimited. Changes apply to every account on the plan.</DialogDescription>
        </DialogHeader>
        <form id="plan-form" onSubmit={onSubmit} noValidate className="space-y-4">
          <div className="space-y-1.5">
            <Label htmlFor="plan-name">Name</Label>
            <Input id="plan-name" placeholder="Basic" aria-invalid={!!errors.name} {...form.register('name', { required: 'Enter a name.' })} />
            <FieldError message={errors.name?.message} />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="plan-desc">Description</Label>
            <Input id="plan-desc" {...form.register('description')} />
          </div>
          <div className="grid grid-cols-2 gap-3">
            {LIMITS.map((l) => (
              <div key={l.key} className="space-y-1.5">
                <Label htmlFor={`plan-${l.key}`} className="text-xs">{l.label}</Label>
                <div className="relative">
                  <Input id={`plan-${l.key}`} type="number" inputMode="numeric" min={0} className={l.unit ? 'pr-12' : ''}
                    aria-invalid={!!errors[l.key]} {...form.register(l.key)} />
                  {l.unit && <span className="pointer-events-none absolute top-1/2 right-3 -translate-y-1/2 text-xs text-muted-foreground">{l.unit}</span>}
                </div>
                <FieldError message={errors[l.key]?.message} />
              </div>
            ))}
          </div>
        </form>
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>Cancel</Button>
          <Button type="submit" form="plan-form" disabled={save.isPending}>
            {save.isPending && <Loader2 className="animate-spin" />}
            {plan ? 'Save plan' : 'Create plan'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
