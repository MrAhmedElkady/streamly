import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { AlertTriangle, CheckCircle2, ExternalLink, Globe, Loader2, Lock, Mail, XCircle } from 'lucide-react'
import { useEffect, useState } from 'react'
import { toast } from 'sonner'
import { ConfirmDialog } from '@/components/ConfirmDialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { api, ApiError } from '@/lib/api'
import { timeAgo } from '@/lib/format'

interface ReconfigureStatus { state: 'requested' | 'running' | 'succeeded' | 'failed'; domain: string; port: string; message: string; updated_at: string }
interface Address { managed: boolean; url: string; domain: string; port: number; https: boolean; status: ReconfigureStatus | null }
interface MailInfo { host: string; port: number; username: string; from_address: string; from_name: string; has_password: boolean; configured: boolean; source: 'panel' | 'environment' }
interface ServerData { address: Address; mail: MailInfo }
interface AddressCheck { new_url: string; ips?: string[]; warning?: string }

const key = ['system', 'server'] as const
const fieldMsg = (e: Error) => (e instanceof ApiError ? (Object.values(e.fields)[0]?.[0] ?? e.message) : e.message)

/** Owner-only server settings: address (applied by root, like updates) and email. */
export function ServerAdmin() {
  const [pending, setPending] = useState<AddressCheck | null>(null)
  const data = useQuery({
    queryKey: key,
    queryFn: () => api.get<ServerData>('system/server'),
    // While a change is applied the server restarts: keep asking.
    refetchInterval: (q) => {
      const st = q.state.data?.address.status?.state
      return pending || st === 'requested' || st === 'running' ? 3000 : false
    },
    retry: pending ? 20 : 1,
  })
  return (
    <div className="space-y-4">
      {data.data && <AddressCard address={data.data.address} pending={pending} setPending={setPending} />}
      {data.data && <MailCard mail={data.data.mail} />}
    </div>
  )
}

function AddressCard({ address, pending, setPending }: { address: Address; pending: AddressCheck | null; setPending: (c: AddressCheck | null) => void }) {
  const [domain, setDomain] = useState(address.domain)
  const [port, setPort] = useState(String(address.port))
  useEffect(() => { setDomain(address.domain); setPort(String(address.port)) }, [address.domain, address.port])
  const st = address.status
  const busy = st?.state === 'requested' || st?.state === 'running'
  useEffect(() => {
    if (pending && st && (st.state === 'succeeded' || st.state === 'failed')) {
      if (st.state === 'succeeded') toast.success('The new address is live', { description: pending.new_url })
      else toast.error('The change was rolled back', { description: st.message })
      setPending(null)
    }
  }, [st, pending, setPending])
  const apply = useMutation({
    mutationFn: () => api.put<AddressCheck>('system/server/address', { domain: domain.trim(), port: Number(port) || 0 }),
    onSuccess: (c) => { setPending(c); toast.info('Applying… the panel restarts in a moment') },
    onError: (e) => toast.error(fieldMsg(e)),
  })
  const changed = domain.trim().toLowerCase() !== address.domain || Number(port) !== address.port
  return (
    <section className="max-w-4xl rounded-lg border border-border bg-surface px-5 py-4">
      <div className="flex items-start gap-3">
        <Globe className="mt-0.5 size-5 shrink-0 text-muted-foreground" />
        <div className="min-w-0 flex-1 space-y-4">
          <div>
            <h2 className="font-medium">Address and HTTPS</h2>
            <p className="text-[0.8125rem] text-muted-foreground">
              With a domain, Streamly is served at https://domain with a free certificate (Caddy, Let's Encrypt), renewed automatically.
              Without one, it answers at http://IP:PORT. The server applies the change itself and goes back to the current address if the panel doesn't come back.
            </p>
          </div>
          <p className="flex flex-wrap items-center gap-2 text-sm">
            Now: <a href={address.url} className="font-medium text-brand hover:underline">{address.url}</a>
            {address.https ? <span className="inline-flex items-center gap-1 text-xs text-status-live"><Lock className="size-3.5" /> HTTPS</span>
              : <span className="text-xs text-status-warn">no HTTPS</span>}
          </p>

          {!address.managed ? (
            <p className="rounded-md bg-surface-sunken px-3 py-2 text-[0.8125rem] text-muted-foreground">
              This server can't change its address from the panel (it wasn't installed with install.sh, or needs this update first). On the server run:
              <code className="mt-1 block font-mono text-xs">sudo bash /opt/streamly/install.sh --reconfigure --domain live.example.com</code>
            </p>
          ) : (
            <form className="grid gap-3 sm:grid-cols-[1fr_8rem_auto] sm:items-end" onSubmit={(e) => e.preventDefault()}>
              <div className="space-y-1.5">
                <Label htmlFor="srv-domain">Domain</Label>
                <Input id="srv-domain" placeholder="live.example.com (empty: no domain)" value={domain} onChange={(e) => setDomain(e.target.value)} disabled={busy} spellCheck={false} />
              </div>
              <div className="space-y-1.5">
                <Label htmlFor="srv-port">Port</Label>
                <Input id="srv-port" type="number" inputMode="numeric" min={1024} max={65535} value={port} onChange={(e) => setPort(e.target.value)} disabled={busy} />
              </div>
              <ConfirmDialog
                trigger={<Button type="button" disabled={!changed || busy || apply.isPending}>{(busy || apply.isPending) && <Loader2 className="animate-spin" />} Apply</Button>}
                title="Change the server address?"
                description={`Streamly restarts (broadcasts reconnect within seconds) and moves to ${domain.trim() ? `https://${domain.trim().toLowerCase()}` : `port ${port}`}. Point the domain's DNS A record at this server first, with ports 80 and 443 open. If the panel doesn't come back, the server returns to ${address.url} by itself.`}
                confirmLabel="Apply"
                onConfirm={() => apply.mutate()}
              />
            </form>
          )}
          {address.managed && <p className="text-xs text-muted-foreground">The port is the one Streamly listens on; with a domain, visitors use 443 and Caddy forwards to it.</p>}

          {pending && (
            <div className="space-y-1 rounded-md border border-border px-3 py-2 text-sm">
              <p className="flex items-center gap-2"><Loader2 className="size-4 animate-spin" /> Applying. When it's done, open <a className="font-medium text-brand hover:underline" href={pending.new_url}>{pending.new_url} <ExternalLink className="inline size-3.5" /></a></p>
              {pending.ips && <p className="text-xs text-muted-foreground">The domain points at {pending.ips.join(', ')}.</p>}
              {pending.warning && <p className="text-xs text-muted-foreground">{pending.warning}</p>}
            </div>
          )}
          {!pending && st && (
            <p className="flex items-center gap-2 text-xs">
              {st.state === 'succeeded' ? <CheckCircle2 className="size-4 text-status-live" /> : st.state === 'failed' ? <XCircle className="size-4 text-status-fail" />
                : <Loader2 className="size-4 animate-spin" />}
              <span>Last change ({st.domain || 'no domain'}{st.port ? `, port ${st.port}` : ''}): {st.message}{st.updated_at ? `, ${timeAgo(st.updated_at)}` : ''}</span>
            </p>
          )}
        </div>
      </div>
    </section>
  )
}

function MailCard({ mail }: { mail: MailInfo }) {
  const qc = useQueryClient()
  const [v, setV] = useState({ host: '', port: '587', username: '', password: '', from_address: '', from_name: '' })
  useEffect(() => {
    setV({ host: mail.host, port: String(mail.port || 587), username: mail.username ?? '', password: '', from_address: mail.from_address ?? '', from_name: mail.from_name ?? 'Streamly' })
  }, [mail])
  const save = useMutation({
    mutationFn: () => api.put('system/server/mail', { ...v, port: Number(v.port) || 0 }),
    onSuccess: () => { toast.success('Email settings saved'); qc.invalidateQueries({ queryKey: key }); qc.invalidateQueries({ queryKey: ['notification-channels'] }) },
    onError: (e) => toast.error(fieldMsg(e)),
  })
  const test = useMutation({
    mutationFn: () => api.post<{ sent_to: string }>('system/server/mail/test'),
    onSuccess: (r) => toast.success(`Test email sent to ${r.sent_to}`),
    onError: (e) => toast.error(fieldMsg(e), { duration: 10000 }),
  })
  const field = (k: keyof typeof v, label: string, props: React.ComponentProps<typeof Input> = {}) => (
    <div className="space-y-1.5">
      <Label htmlFor={`mail-${k}`}>{label}</Label>
      <Input id={`mail-${k}`} value={v[k]} onChange={(e) => setV({ ...v, [k]: e.target.value })} autoComplete="off" spellCheck={false} {...props} />
    </div>
  )
  return (
    <section className="max-w-4xl rounded-lg border border-border bg-surface px-5 py-4">
      <div className="flex items-start gap-3">
        <Mail className="mt-0.5 size-5 shrink-0 text-muted-foreground" />
        <div className="min-w-0 flex-1 space-y-4">
          <div>
            <h2 className="font-medium">Email server</h2>
            <p className="text-[0.8125rem] text-muted-foreground">
              Used for email alerts. Any SMTP service works (Gmail with an app password, Zoho, Brevo, your host's mail). Applies at once, no restart.
            </p>
          </div>
          {!mail.configured && <p className="flex items-center gap-2 text-xs text-status-warn"><AlertTriangle className="size-4" /> Not set up: email alerts aren't sent.</p>}
          <form className="grid gap-3 sm:grid-cols-2" onSubmit={(e) => { e.preventDefault(); save.mutate() }}>
            {field('host', 'SMTP server', { placeholder: 'smtp.gmail.com' })}
            {field('port', 'Port', { type: 'number', inputMode: 'numeric', placeholder: '587' })}
            {field('username', 'Username', { placeholder: 'you@example.com' })}
            {field('password', 'Password', { type: 'password', autoComplete: 'new-password', placeholder: mail.has_password ? 'Leave empty to keep it' : 'App password' })}
            {field('from_address', 'Send from', { type: 'email', placeholder: 'alerts@example.com' })}
            {field('from_name', 'Sender name', { placeholder: 'Streamly' })}
            <div className="flex flex-wrap gap-2 sm:col-span-2">
              <Button type="submit" disabled={save.isPending}>{save.isPending && <Loader2 className="animate-spin" />} Save</Button>
              <Button type="button" variant="outline" disabled={!mail.configured || test.isPending} onClick={() => test.mutate()}>
                {test.isPending && <Loader2 className="animate-spin" />} Send me a test email
              </Button>
            </div>
          </form>
        </div>
      </div>
    </section>
  )
}
