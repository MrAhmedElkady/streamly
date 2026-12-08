import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { AlertTriangle, ArrowUpCircle, CheckCircle2, ExternalLink, Loader2, RefreshCw } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { toast } from 'sonner'
import { ConfirmDialog } from '@/components/ConfirmDialog'
import { Button } from '@/components/ui/button'
import { api } from '@/lib/api'
import { timeAgo } from '@/lib/format'

export interface UpdateInfo {
  current: string
  latest: { version: string; name: string; notes: string; url: string; published_at: string } | null
  available: boolean
  mode: 'managed' | 'docker' | 'manual'
  status: { state: 'requested' | 'running' | 'succeeded' | 'failed'; version: string; message: string; updated_at: string } | null
  check_error?: string
  checked_at: string
}

export const updateKey = ['system', 'update'] as const

export function useUpdateInfo(opts: { refresh?: boolean; poll?: boolean } = {}) {
  return useQuery({
    queryKey: updateKey,
    queryFn: () => api.get<UpdateInfo>(`system/update${opts.refresh ? '?refresh=1' : ''}`),
    refetchInterval: opts.poll ? 3000 : false,
    retry: opts.poll ? true : 1,
    staleTime: 60_000,
  })
}

/** Settings → Updates: current version, the latest release, and one-click updates. */
export function UpdateSettings() {
  const qc = useQueryClient()
  const [updating, setUpdating] = useState<string | null>(null)
  const { data, isPending, isError, error, refetch, isFetching } = useUpdateInfo({ poll: !!updating })
  const startedFrom = useRef<string | null>(null)

  const check = useMutation({
    mutationFn: () => api.get<UpdateInfo>('system/update?refresh=1'),
    onSuccess: (info) => qc.setQueryData(updateKey, info),
    onError: (e) => toast.error(e.message),
  })
  const install = useMutation({
    mutationFn: (version: string) => api.post('system/update', { version }),
    onSuccess: (_d, version) => {
      startedFrom.current = data?.current ?? null
      setUpdating(version)
    },
    onError: (e) => toast.error(e.message),
  })

  // Follow the update: the server restarts during it (requests fail for a
  // moment), then answers with the new version.
  useEffect(() => {
    if (!updating || !data) return
    if (data.current === updating && data.current !== startedFrom.current) {
      toast.success(`Streamly ${updating} is installed`, { description: 'Reloading the panel…' })
      setTimeout(() => window.location.reload(), 1500)
      setUpdating(null)
    } else if (data.status?.state === 'failed' && data.status.version === updating) {
      toast.error('The update did not finish', { description: data.status.message, duration: 15000 })
      setUpdating(null)
    }
  }, [data, updating])

  if (isPending) return <p className="flex items-center gap-2 text-sm text-muted-foreground"><Loader2 className="size-4 animate-spin" /> Checking…</p>
  if (isError && !updating) {
    return (
      <div className="max-w-3xl space-y-3 rounded-lg border border-border bg-surface p-5 text-sm">
        <p className="text-status-fail">{error.message}</p>
        <Button size="sm" variant="outline" onClick={() => refetch()}>Try again</Button>
      </div>
    )
  }
  if (!data) return null

  const latest = data.latest
  const busy = !!updating || data.status?.state === 'requested' || data.status?.state === 'running'

  return (
    <div className="max-w-3xl space-y-4">
      <section className="rounded-lg border border-border bg-surface">
        <div className="flex flex-wrap items-center gap-4 px-5 py-4">
          <div className="flex-1">
            <p className="text-xs text-muted-foreground">Installed version</p>
            <p className="tabular text-xl font-semibold">{data.current}</p>
          </div>
          <div className="flex-1">
            <p className="text-xs text-muted-foreground">Latest release</p>
            <p className="tabular text-xl font-semibold">{latest?.version ?? '—'}</p>
          </div>
          <Button variant="outline" size="sm" onClick={() => check.mutate()} disabled={check.isPending || busy}>
            <RefreshCw className={check.isPending || isFetching ? 'animate-spin' : ''} /> Check now
          </Button>
        </div>
        <div className="border-t border-border px-5 py-3 text-sm">
          {busy ? (
            <p className="flex items-center gap-2"><Loader2 className="size-4 animate-spin text-brand" />
              {data.status?.state === 'running' ? `Installing ${data.status.version}… The panel restarts when it is done.` : 'Starting the update…'}
            </p>
          ) : data.check_error ? (
            <p className="flex items-start gap-2 text-status-warn"><AlertTriangle className="mt-0.5 size-4 shrink-0" />Could not check for updates: {data.check_error}</p>
          ) : data.current === 'dev' ? (
            <p className="text-muted-foreground">This is a development build. Update it with git; releases are offered to installed versions only.</p>
          ) : data.available && latest ? (
            <p className="flex items-center gap-2 text-brand"><ArrowUpCircle className="size-4" /> {latest.version} is available.</p>
          ) : (
            <p className="flex items-center gap-2 text-status-live"><CheckCircle2 className="size-4" /> Streamly is up to date.</p>
          )}
          {data.status?.state === 'failed' && !busy && (
            <p className="mt-2 text-status-fail">Last update to {data.status.version} failed: {data.status.message}</p>
          )}
          <p className="mt-1 text-xs text-subtle-foreground">Checked {timeAgo(data.checked_at)}</p>
        </div>
      </section>

      {latest && data.available && (
        <section className="rounded-lg border border-border bg-surface">
          <div className="flex flex-wrap items-center gap-3 border-b border-border px-5 py-3">
            <h3 className="flex-1 font-medium">{latest.name || latest.version}</h3>
            <a href={latest.url} target="_blank" rel="noreferrer" className="flex items-center gap-1 text-xs text-muted-foreground hover:text-foreground">
              Release page <ExternalLink className="size-3" />
            </a>
            {data.mode === 'managed' && (
              <ConfirmDialog
                trigger={<Button size="sm" disabled={busy || install.isPending}>{install.isPending && <Loader2 className="animate-spin" />}Update to {latest.version}</Button>}
                title={`Update Streamly to ${latest.version}?`}
                description="Streamly backs up the database, installs the new version and restarts (live broadcasts resume after a few seconds). If the new version does not start, it rolls back automatically."
                confirmLabel={`Update to ${latest.version}`}
                onConfirm={() => install.mutate(latest.version)}
              />
            )}
          </div>
          {latest.notes && <pre className="max-h-80 overflow-auto px-5 py-4 font-sans text-sm whitespace-pre-wrap text-muted-foreground">{latest.notes}</pre>}
          {data.mode !== 'managed' && (
            <div className="border-t border-border px-5 py-3 text-sm">
              <p className="mb-2 text-muted-foreground">
                {data.mode === 'docker' ? 'This installation runs in Docker. Pull the new image and recreate the container:' : 'This installation was not set up with install.sh. Upgrade it on the server:'}
              </p>
              <code className="block rounded-md border border-border bg-[#101214] px-3 py-2 font-mono text-xs break-all text-[#c9ced4]">
                {data.mode === 'docker'
                  ? `docker pull ghcr.io/mrahmedelkady/streamly:${latest.version.replace(/^v/, '')} && docker compose up -d`
                  : `sudo bash install.sh --upgrade --version ${latest.version}`}
              </code>
            </div>
          )}
        </section>
      )}
    </div>
  )
}
