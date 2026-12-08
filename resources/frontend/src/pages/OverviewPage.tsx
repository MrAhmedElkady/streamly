import { useQuery } from '@tanstack/react-query'
import { Check, Circle } from 'lucide-react'
import { Link } from 'react-router'
import { Page, PageHeader } from '@/components/PageHeader'
import { useSession } from '@/features/auth/api'
import { api } from '@/lib/api'
import { cn } from '@/lib/utils'
import type { SystemInfo } from '@/types/api'

interface Step {
  label: string
  done: boolean
  detail: string
  to?: string
}

export function OverviewPage() {
  const { data: session } = useSession()
  const info = useQuery({ queryKey: ['system', 'info'], queryFn: () => api.get<SystemInfo>('system/info') })
  const firstName = session?.user.name.split(' ')[0]

  const steps: Step[] = [
    { label: 'Sign in', done: true, detail: 'Your account and permissions are active.' },
    { label: 'Choose how Streamly looks', done: false, detail: 'Theme, accent color and density.', to: '/settings' },
    { label: 'Add a source', done: false, detail: 'An HLS URL, RTMP input or a video file.', to: '/sources' },
    { label: 'Add a destination', done: false, detail: 'Telegram, YouTube or a custom RTMP server.', to: '/destinations' },
    { label: 'Go live', done: false, detail: 'Create a broadcast and start it.', to: '/broadcasts' },
  ]

  return (
    <>
      <PageHeader
        title={firstName ? `Good to see you, ${firstName}` : 'Overview'}
        description="Nothing is on air. Live broadcasts, server load and recent events will show here once broadcasting is set up."
      />
      <Page>
        <div className="grid gap-6 lg:grid-cols-[minmax(0,1fr)_20rem]">
          <section aria-labelledby="setup" className="rounded-lg border border-border bg-surface">
            <h2 id="setup" className="border-b border-border px-5 py-3 text-base font-medium">Set up your control room</h2>
            <ol>
              {steps.map((step) => (
                <li key={step.label} className="flex items-start gap-3 border-b border-border px-5 py-3.5 last:border-b-0">
                  <span
                    className={cn(
                      'mt-0.5 grid size-5 shrink-0 place-items-center rounded-full border',
                      step.done ? 'border-status-live bg-status-live/15 text-status-live' : 'border-border-strong text-subtle-foreground',
                    )}
                  >
                    {step.done ? <Check className="size-3" /> : <Circle className="size-1.5 fill-current" />}
                  </span>
                  <div className="min-w-0 flex-1">
                    {step.to && !step.done ? (
                      <Link to={step.to} className="font-medium hover:text-brand focus-visible:text-brand focus-visible:outline-none">
                        {step.label}
                      </Link>
                    ) : (
                      <p className={cn('font-medium', step.done && 'text-muted-foreground')}>{step.label}</p>
                    )}
                    <p className="text-muted-foreground">{step.detail}</p>
                  </div>
                </li>
              ))}
            </ol>
          </section>

          <section aria-labelledby="system" className="h-fit rounded-lg border border-border bg-surface">
            <h2 id="system" className="border-b border-border px-5 py-3 text-base font-medium">This installation</h2>
            <dl className="grid grid-cols-[auto_1fr] gap-x-6 gap-y-2.5 px-5 py-4 text-[0.8125rem]">
              <dt className="text-muted-foreground">Name</dt>
              <dd className="truncate">{info.data?.name ?? '…'}</dd>
              <dt className="text-muted-foreground">Environment</dt>
              <dd className="capitalize">{info.data?.env ?? '…'}</dd>
              <dt className="text-muted-foreground">Goravel</dt>
              <dd className="tabular">{info.data?.goravel_version ?? '…'}</dd>
              <dt className="text-muted-foreground">Your role</dt>
              <dd className="capitalize">{session?.roles.join(', ')}</dd>
            </dl>
            {info.isError && <p className="px-5 pb-4 text-xs text-status-fail">Couldn't load system details.</p>}
          </section>
        </div>
      </Page>
    </>
  )
}
