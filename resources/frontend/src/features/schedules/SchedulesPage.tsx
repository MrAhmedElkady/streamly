import { addDays, addMonths, endOfMonth, endOfWeek, format, isSameDay, isSameMonth, startOfMonth, startOfWeek } from 'date-fns'
import { CalendarClock, ChevronLeft, ChevronRight, Loader2, MoreHorizontal, Plus } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { toast } from 'sonner'
import { ConfirmDialog } from '@/components/ConfirmDialog'
import { EmptyState } from '@/components/EmptyState'
import { Page, PageHeader } from '@/components/PageHeader'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { useCan } from '@/features/auth/api'
import { useBroadcasts } from '@/features/broadcasts/api'
import { ApiError } from '@/lib/api'
import { parseTime } from '@/lib/format'
import { cn } from '@/lib/utils'
import { useDeleteSchedule, useOccurrences, useSaveSchedule, useSchedules, type Schedule } from './api'

const DAYS = ['MO', 'TU', 'WE', 'TH', 'FR', 'SA', 'SU'] as const
const DAY_LABEL: Record<string, string> = { MO: 'Mon', TU: 'Tue', WE: 'Wed', TH: 'Thu', FR: 'Fri', SA: 'Sat', SU: 'Sun' }
const browserTZ = Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC'
const TIMEZONES = (() => {
  try {
    return (Intl as unknown as { supportedValuesOf: (k: string) => string[] }).supportedValuesOf('timeZone')
  } catch {
    return ['UTC', browserTZ]
  }
})()

export function SchedulesPage() {
  const [month, setMonth] = useState(() => startOfMonth(new Date()))
  const gridStart = startOfWeek(month, { weekStartsOn: 1 })
  const gridEnd = endOfWeek(endOfMonth(month), { weekStartsOn: 1 })
  const occ = useOccurrences(gridStart, addDays(gridEnd, 1))
  const schedules = useSchedules()
  const broadcasts = useBroadcasts()
  const canManage = useCan('schedules.manage')
  const [editing, setEditing] = useState<Schedule | null | undefined>(undefined)
  const [picked, setPicked] = useState(() => new Date()) // phones: the day listed under the calendar
  const del = useDeleteSchedule()
  const names = new Map((broadcasts.data ?? []).map((b) => [b.id, b.name]))

  const days = useMemo(() => {
    const out: Date[] = []
    for (let d = gridStart; d <= gridEnd; d = addDays(d, 1)) out.push(d)
    return out
  }, [gridStart.getTime(), gridEnd.getTime()]) // eslint-disable-line react-hooks/exhaustive-deps

  return (
    <>
      <PageHeader
        title="Schedules"
        description="Start and stop broadcasts automatically, once or on a repeating plan. Times shown in your browser's time zone."
        actions={canManage && <Button onClick={() => setEditing(null)}><Plus /> New schedule</Button>}
      />
      <Page>
        <div className="grid gap-6 xl:grid-cols-[minmax(0,1fr)_22rem]">
          <section aria-label="Calendar" className="rounded-lg border border-border bg-surface">
            <div className="flex items-center justify-between border-b border-border px-4 py-2.5">
              <h2 className="text-base font-medium">{format(month, 'MMMM yyyy')}</h2>
              <div className="flex items-center gap-1">
                <Button variant="ghost" size="icon-sm" aria-label="Previous month" onClick={() => setMonth(addMonths(month, -1))}><ChevronLeft /></Button>
                <Button variant="outline" size="sm" onClick={() => setMonth(startOfMonth(new Date()))}>Today</Button>
                <Button variant="ghost" size="icon-sm" aria-label="Next month" onClick={() => setMonth(addMonths(month, 1))}><ChevronRight /></Button>
              </div>
            </div>
            <div className="grid grid-cols-7 border-b border-border text-center text-2xs text-subtle-foreground">
              {DAYS.map((d) => <div key={d} className="py-1.5">{DAY_LABEL[d]}</div>)}
            </div>
            <div className="grid grid-cols-7">
              {days.map((d) => {
                const items = (occ.data ?? []).filter((o) => isSameDay(parseTime(o.start), d))
                return (
                  <div key={d.toISOString()} role="button" tabIndex={-1} onClick={() => setPicked(d)}
                    className={cn('min-h-12 border-r border-b border-border p-1 [&:nth-child(7n)]:border-r-0 sm:min-h-24 sm:cursor-default sm:p-1.5',
                      !isSameMonth(d, month) && 'bg-surface-sunken/50', isSameDay(d, picked) && 'max-sm:bg-accent')}>
                    <p className={cn('tabular mb-1 text-xs', isSameDay(d, new Date()) ? 'inline-grid size-5 place-items-center rounded-full bg-brand text-primary-foreground' : 'text-muted-foreground')}>{format(d, 'd')}</p>
                    {/* Phones: a dot per run; the list below shows the picked day. */}
                    <div className="flex flex-wrap gap-0.5 sm:hidden" aria-hidden>
                      {items.slice(0, 3).map((o, i) => <span key={i} className={cn('size-1.5 rounded-full', o.enabled ? 'bg-brand' : 'bg-subtle-foreground')} />)}
                    </div>
                    <ul className="hidden space-y-0.5 sm:block">
                      {items.slice(0, 4).map((o, i) => (
                        <li key={i} title={`${o.broadcast_name} at ${format(parseTime(o.start), 'HH:mm')}`}
                          className={cn('truncate rounded px-1 py-0.5 text-2xs', o.enabled ? 'bg-brand-soft text-foreground' : 'bg-surface-raised text-subtle-foreground line-through')}>
                          <span className="tabular">{format(parseTime(o.start), 'HH:mm')}</span> {o.broadcast_name}
                        </li>
                      ))}
                      {items.length > 4 && <li className="px-1 text-2xs text-muted-foreground">+{items.length - 4} more</li>}
                    </ul>
                  </div>
                )
              })}
            </div>
            <DayAgenda day={picked} items={(occ.data ?? []).filter((o) => isSameDay(parseTime(o.start), picked))} />
          </section>

          <section aria-labelledby="sched-list" className="h-fit rounded-lg border border-border bg-surface">
            <h2 id="sched-list" className="border-b border-border px-4 py-2.5 text-base font-medium">All schedules</h2>
            {!schedules.data?.length ? (
              <div className="p-4"><EmptyState icon={CalendarClock} title="Nothing scheduled" description="Pick a broadcast and a time. Streamly starts it then, and stops it after the duration you set." /></div>
            ) : (
              <ul>
                {schedules.data.map((s) => (
                  <li key={s.id} className="flex items-start gap-2 border-b border-border px-4 py-3 last:border-b-0">
                    <div className="min-w-0 flex-1">
                      <p className={cn('truncate font-medium', !s.enabled && 'text-muted-foreground line-through')}>{names.get(s.broadcast_id) ?? 'Broadcast'}</p>
                      <p className="text-xs text-muted-foreground">{s.describe}</p>
                      <p className="text-xs text-subtle-foreground">
                        {s.next_run_at ? `Next: ${format(parseTime(s.next_run_at), 'EEE d MMM, HH:mm')}` : 'No upcoming run'}
                        {s.duration_seconds ? `, runs ${Math.round(s.duration_seconds / 60)} min` : ''}
                      </p>
                    </div>
                    {canManage && (
                      <DropdownMenu>
                        <DropdownMenuTrigger asChild><Button variant="ghost" size="icon-sm" aria-label="Schedule actions"><MoreHorizontal /></Button></DropdownMenuTrigger>
                        <DropdownMenuContent align="end">
                          <DropdownMenuItem onSelect={() => setEditing(s)}>Edit</DropdownMenuItem>
                          <ConfirmDialog trigger={<DropdownMenuItem onSelect={(e) => e.preventDefault()} className="text-status-fail">Delete</DropdownMenuItem>}
                            title="Delete this schedule?" description="The broadcast stays; it just won't start automatically anymore." confirmLabel="Delete schedule" destructive
                            onConfirm={() => del.mutate(s.id, { onSuccess: () => toast.success('Schedule deleted'), onError: (e) => toast.error(e.message) })} />
                        </DropdownMenuContent>
                      </DropdownMenu>
                    )}
                  </li>
                ))}
              </ul>
            )}
          </section>
        </div>
      </Page>
      <ScheduleDialog schedule={editing} onClose={() => setEditing(undefined)} />
    </>
  )
}

/** Phones: the runs of the day tapped in the calendar. */
function DayAgenda({ day, items }: { day: Date; items: { broadcast_name: string; start: string; enabled: boolean }[] }) {
  return (
    <div className="sm:hidden">
      <p className="px-4 pt-3 pb-1 text-xs font-medium text-muted-foreground">{format(day, 'EEEE d MMMM')}</p>
      {items.length === 0 ? <p className="px-4 pb-4 text-sm text-subtle-foreground">Nothing scheduled.</p> : (
        <ul className="pb-2">
          {items.map((o, i) => (
            <li key={i} className={cn('flex items-center gap-3 px-4 py-2 text-sm', !o.enabled && 'text-subtle-foreground line-through')}>
              <span className="tabular w-12 shrink-0 text-muted-foreground">{format(parseTime(o.start), 'HH:mm')}</span>
              <span className="truncate">{o.broadcast_name}</span>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

function parseRule(rrule: string | null) {
  const r = rrule ?? ''
  const freq = /FREQ=(\w+)/.exec(r)?.[1] ?? 'DAILY'
  const byday = /BYDAY=([A-Z,]+)/.exec(r)?.[1]?.split(',') ?? []
  return { freq: freq === 'WEEKLY' ? 'WEEKLY' : freq === 'HOURLY' ? 'HOURLY' : 'DAILY', byday }
}

function ScheduleDialog({ schedule, onClose }: { schedule: Schedule | null | undefined; onClose: () => void }) {
  const open = schedule !== undefined
  const broadcasts = useBroadcasts()
  const save = useSaveSchedule(schedule?.id)
  const [broadcastId, setBroadcastId] = useState('')
  const [kind, setKind] = useState<'once' | 'recurring'>('once')
  const [tz, setTz] = useState(browserTZ)
  const [start, setStart] = useState('')
  const [freq, setFreq] = useState('DAILY')
  const [days, setDays] = useState<string[]>([])
  const [useDuration, setUseDuration] = useState(true)
  const [minutes, setMinutes] = useState(60)
  const [enabled, setEnabled] = useState(true)
  const [errors, setErrors] = useState<Record<string, string[]>>({})

  useEffect(() => {
    if (!open) return
    const s = schedule
    const inAnHour = new Date(Date.now() + 3600_000)
    inAnHour.setMinutes(0, 0, 0)
    setBroadcastId(s?.broadcast_id ?? '')
    setKind(s?.kind ?? 'once')
    setTz(s?.timezone ?? browserTZ)
    setStart(s?.starts_at ?? format(inAnHour, "yyyy-MM-dd'T'HH:mm"))
    const r = parseRule(s?.rrule ?? null)
    setFreq(r.freq)
    setDays(r.byday)
    setUseDuration(s ? s.duration_seconds !== null : true)
    setMinutes(s?.duration_seconds ? Math.round(s.duration_seconds / 60) : 60)
    setEnabled(s?.enabled ?? true)
    setErrors({})
  }, [open, schedule])

  const submit = () => {
    const rrule = kind === 'once' ? '' : freq === 'WEEKLY' && days.length ? `FREQ=WEEKLY;BYDAY=${days.join(',')}` : `FREQ=${freq}`
    save.mutate({ broadcast_id: broadcastId, kind, timezone: tz, starts_at: start, rrule, duration_seconds: useDuration ? minutes * 60 : null, enabled }, {
      onSuccess: () => { toast.success(schedule ? 'Schedule saved' : 'Schedule created'); onClose() },
      onError: (e) => { if (e instanceof ApiError && Object.keys(e.fields).length) setErrors(e.fields); else toast.error(e.message) },
    })
  }
  const err = (k: string) => errors[k]?.[0] && <p className="text-xs text-status-fail">{errors[k][0]}</p>

  return (
    <Dialog open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="bg-popover sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>{schedule ? 'Edit schedule' : 'New schedule'}</DialogTitle>
          <DialogDescription>If Streamly was down at start time and the start is more than 10 minutes late, that run is skipped.</DialogDescription>
        </DialogHeader>
        <div className="space-y-4">
          <div className="space-y-1.5">
            <Label htmlFor="sc-b">Broadcast</Label>
            <select id="sc-b" value={broadcastId} onChange={(e) => setBroadcastId(e.target.value)} className="h-[var(--control-h)] w-full rounded-md border border-input bg-surface-sunken/60 px-2 text-sm">
              <option value="">Choose a broadcast</option>
              {broadcasts.data?.map((b) => <option key={b.id} value={b.id}>{b.name}</option>)}
            </select>
            {err('broadcast_id')}
          </div>
          <div className="flex rounded-md border border-input p-0.5">
            {(['once', 'recurring'] as const).map((k) => (
              <button key={k} type="button" aria-pressed={kind === k} onClick={() => setKind(k)}
                className={cn('h-7 flex-1 rounded-[4px] text-sm text-muted-foreground', kind === k && 'bg-accent text-foreground')}>{k === 'once' ? 'Once' : 'Repeats'}</button>
            ))}
          </div>
          <div className="grid gap-3 sm:grid-cols-2">
            <div className="space-y-1.5">
              <Label htmlFor="sc-start">{kind === 'once' ? 'Starts at' : 'First start'}</Label>
              <Input id="sc-start" type="datetime-local" value={start} onChange={(e) => setStart(e.target.value)} />
              {err('starts_at')}
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="sc-tz">Time zone</Label>
              <select id="sc-tz" value={tz} onChange={(e) => setTz(e.target.value)} className="h-[var(--control-h)] w-full rounded-md border border-input bg-surface-sunken/60 px-2 text-sm">
                {TIMEZONES.map((t) => <option key={t} value={t}>{t}</option>)}
              </select>
            </div>
          </div>
          {kind === 'recurring' && (
            <div className="space-y-2">
              <Label id="schedule-repeats-label">Repeats</Label>
              <div role="group" aria-labelledby="schedule-repeats-label" className="flex rounded-md border border-input p-0.5">
                {[['HOURLY', 'Every hour'], ['DAILY', 'Every day'], ['WEEKLY', 'On days']].map(([v, l]) => (
                  <button key={v} type="button" aria-pressed={freq === v} onClick={() => setFreq(v)}
                    className={cn('h-7 flex-1 rounded-[4px] text-xs text-muted-foreground', freq === v && 'bg-accent text-foreground')}>{l}</button>
                ))}
              </div>
              {freq === 'WEEKLY' && (
                <div className="flex gap-1">
                  {DAYS.map((d) => (
                    <button key={d} type="button" aria-pressed={days.includes(d)} onClick={() => setDays((x) => (x.includes(d) ? x.filter((y) => y !== d) : [...x, d]))}
                      className={cn('h-8 flex-1 rounded-md border text-xs', days.includes(d) ? 'border-brand bg-brand-soft' : 'border-input text-muted-foreground')}>{DAY_LABEL[d]}</button>
                  ))}
                </div>
              )}
              {err('rrule')}
              <p className="text-xs text-muted-foreground">Repeats keep the same local time across daylight-saving changes.</p>
            </div>
          )}
          <div className="space-y-2">
            <label className="flex items-center gap-2.5 text-sm"><Switch checked={useDuration} onCheckedChange={setUseDuration} />Stop automatically</label>
            {useDuration && (
              <div className="flex items-center gap-2">
                <Input type="number" min={1} max={10080} value={minutes} onChange={(e) => setMinutes(Number(e.target.value))} className="tabular w-28" aria-label="Duration in minutes" />
                <span className="text-sm text-muted-foreground">minutes after it starts</span>
              </div>
            )}
            {err('duration_seconds')}
          </div>
          {schedule && <label className="flex items-center gap-2.5 text-sm"><Switch checked={enabled} onCheckedChange={setEnabled} />Enabled</label>}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>Cancel</Button>
          <Button onClick={submit} disabled={save.isPending || !broadcastId}>{save.isPending && <Loader2 className="animate-spin" />}{schedule ? 'Save schedule' : 'Create schedule'}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
