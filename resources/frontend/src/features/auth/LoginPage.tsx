import { zodResolver } from '@hookform/resolvers/zod'
import { Loader2 } from 'lucide-react'
import { useForm } from 'react-hook-form'
import { Navigate, useNavigate, useSearchParams } from 'react-router'
import { HouseClock } from '@/components/HouseClock'
import { Wordmark } from '@/components/Wordmark'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ApiError } from '@/lib/api'
import { useLogin, useSession } from './api'
import { loginSchema, type LoginInput } from './schemas'

function safeNext(next: string | null) {
  // Only same-app paths; never protocol-relative or absolute URLs.
  return next && next.startsWith('/') && !next.startsWith('//') ? next : '/'
}

export function LoginPage() {
  const { data: session } = useSession()
  const [params] = useSearchParams()
  const navigate = useNavigate()
  const login = useLogin()
  const form = useForm<LoginInput>({
    resolver: zodResolver(loginSchema),
    defaultValues: { email: '', password: '' },
  })

  if (session) return <Navigate to={safeNext(params.get('next'))} replace />

  const onSubmit = form.handleSubmit((values) =>
    login.mutate(values, {
      onSuccess: () => navigate(safeNext(params.get('next')), { replace: true }),
      onError: (err) => {
        if (err instanceof ApiError) {
          for (const [field, messages] of Object.entries(err.fields)) {
            if (field === 'email' || field === 'password') form.setError(field, { message: messages[0] })
          }
        }
      },
    }),
  )

  const formError =
    login.error instanceof ApiError && Object.keys(login.error.fields).length === 0
      ? login.error.message
      : login.error && !(login.error instanceof ApiError)
        ? "Can't reach the server. Check your connection and try again."
        : null

  const { errors } = form.formState

  return (
    <div className="grid min-h-dvh bg-background lg:grid-cols-[minmax(24rem,32rem)_1fr]">
      <main className="flex flex-col justify-between border-border px-8 py-8 sm:px-12 lg:border-r">
        <Wordmark />

        <div className="w-full max-w-sm py-16">
          <h1 className="text-3xl font-semibold">Sign in to the control room</h1>
          <p className="mt-2 text-muted-foreground">Use the account your Streamly owner created for you.</p>

          <form onSubmit={onSubmit} noValidate className="mt-10 space-y-5">
            <div className="space-y-1.5">
              <Label htmlFor="email">Email</Label>
              <Input
                id="email"
                type="email"
                autoComplete="username"
                autoFocus
                aria-invalid={!!errors.email}
                aria-describedby={errors.email ? 'email-error' : undefined}
                {...form.register('email')}
              />
              {errors.email && (
                <p id="email-error" className="text-xs text-status-fail">
                  {errors.email.message}
                </p>
              )}
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="password">Password</Label>
              <Input
                id="password"
                type="password"
                autoComplete="current-password"
                aria-invalid={!!errors.password}
                aria-describedby={errors.password ? 'password-error' : undefined}
                {...form.register('password')}
              />
              {errors.password && (
                <p id="password-error" className="text-xs text-status-fail">
                  {errors.password.message}
                </p>
              )}
            </div>

            {formError && (
              <p role="alert" className="rounded-md border border-status-fail/30 bg-status-fail/10 px-3 py-2 text-sm text-status-fail">
                {formError}
              </p>
            )}

            <Button type="submit" className="w-full" disabled={login.isPending}>
              {login.isPending && <Loader2 className="animate-spin" aria-hidden />}
              Sign in
            </Button>
          </form>
        </div>

        <p className="text-xs text-subtle-foreground">
          Forgot your password? Ask an owner to reset it from Settings.
        </p>
      </main>

      <ProgramMonitor />
    </div>
  )
}

/** The right-hand panel: an idle program monitor with title-safe guides. */
function ProgramMonitor() {
  return (
    <aside aria-hidden className="hidden items-center justify-center bg-surface-sunken p-12 lg:flex">
      <div className="w-full max-w-3xl">
        <div className="relative aspect-video overflow-hidden rounded-lg border border-border-strong bg-[#0d0f11]">
          {/* action-safe (93%) and title-safe (90%) guides */}
          <div className="absolute inset-[3.5%] rounded-[2px] border border-dashed border-white/10" />
          <div className="absolute inset-[5%] border border-white/[0.06]" />
          <div className="absolute inset-0 grid place-items-center">
            <div className="text-center">
              <p className="display text-4xl font-medium text-white/80">
                <HouseClock />
              </p>
              <p className="mt-2 text-sm text-white/40">No program output</p>
            </div>
          </div>
          <div className="absolute bottom-[7%] left-[7%] flex items-center gap-2 text-xs text-white/45">
            <span className="size-2 rounded-full bg-status-idle" />
            Standby
          </div>
        </div>
        <div className="mt-3 flex justify-between text-xs text-subtle-foreground">
          <span>Program</span>
          <span className="tabular">1920 × 1080</span>
        </div>
      </div>
    </aside>
  )
}
