import { isRouteErrorResponse, Link, useRouteError } from 'react-router'
import { Button } from '@/components/ui/button'

/** Shown instead of the router's developer screen when a page crashes. */
export function RouteError() {
  const error = useRouteError()
  const message = isRouteErrorResponse(error) ? `${error.status} ${error.statusText}` : error instanceof Error ? error.message : 'Unknown error'
  return (
    <div className="px-[var(--gutter)] py-10">
      <h1 className="text-2xl font-semibold">This page hit an error</h1>
      <p className="mt-2 max-w-[65ch] text-muted-foreground">Reload to try again. If it keeps happening, the details below help when reporting it.</p>
      <pre className="mt-4 max-w-3xl overflow-x-auto rounded-md border border-border bg-surface-sunken p-3 font-mono text-xs text-status-fail">{message}</pre>
      <div className="mt-6 flex gap-2">
        <Button onClick={() => window.location.reload()}>Reload</Button>
        <Button asChild variant="outline"><Link to="/">Go to overview</Link></Button>
      </div>
    </div>
  )
}
