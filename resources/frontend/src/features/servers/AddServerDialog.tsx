import { Check, Copy, Plus, RefreshCw } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { useCan } from '@/features/auth/api'
import { api } from '@/lib/api'
import { copyText } from '@/lib/browser'

interface EnrollmentToken { token: string; expires_at: string; install_script_url: string; version: string }

/** Single quotes for a shell argument. */
const sq = (v: string) => (/^[A-Za-z0-9_.:/@-]+$/.test(v) ? v : `'${v.replace(/'/g, `'\\''`)}'`)

/** Adding a remote server: one command on that machine does everything. */
export function AddServerDialog() {
  const can = useCan('servers.manage')
  const [open, setOpen] = useState(false)
  const [token, setToken] = useState<EnrollmentToken | null>(null)
  const [name, setName] = useState('')
  const [copied, setCopied] = useState<string | null>(null)
  if (!can) return null
  // In development the SPA runs on Vite (:5173) and agents talk to Goravel (:3000).
  const origin = import.meta.env.DEV ? window.location.origin.replace(':5173', ':3000') : window.location.origin
  const install = token
    ? `curl -fsSL ${token.install_script_url} | sudo bash -s -- --agent --server ${origin} --token ${token.token}` +
      (name.trim() ? ` --name ${sq(name.trim())}` : '') + (token.version ? ` --version ${token.version}` : '')
    : ''
  const manual = token ? `streamly-agent enroll --server ${origin} --token ${token.token}${name.trim() ? ` --name ${sq(name.trim())}` : ''}` : ''
  const create = async () => {
    setToken(null)
    try {
      setToken(await api.post<EnrollmentToken>('servers/enrollment-tokens'))
    } catch (e) {
      toast.error((e as Error).message)
    }
  }
  const copy = async (text: string) => {
    try {
      await copyText(text)
    } catch (e) {
      toast.error((e as Error).message)
      return
    }
    setCopied(text)
    setTimeout(() => setCopied(null), 1500)
  }
  const Cmd = ({ text }: { text: string }) => (
    <div className="flex items-start gap-2 rounded-md border border-border bg-[#101214] p-2">
      <code className="min-w-0 flex-1 font-mono text-xs break-all text-[#c9ced4]">{text}</code>
      <Button variant="ghost" size="icon-sm" className="size-7 shrink-0" aria-label="Copy command" onClick={() => copy(text)}>
        {copied === text ? <Check /> : <Copy />}
      </Button>
    </div>
  )
  return (
    <Dialog open={open} onOpenChange={(o) => { setOpen(o); if (!o) { setToken(null); setName('') } }}>
      <Button onClick={() => { setOpen(true); void create() }}><Plus /> Add server</Button>
      <DialogContent className="bg-popover sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>Add a streaming server</DialogTitle>
          <DialogDescription>
            Another Linux machine (amd64 or ARM) that runs broadcasts for this panel. It connects out to this panel, so it needs no open ports,
            and you control it from here: what runs on it, updates, removal.
          </DialogDescription>
        </DialogHeader>
        {token ? (
          <ol className="space-y-4 text-sm">
            <li className="space-y-1.5">
              <Label htmlFor="srv-name">1. Name it (optional)</Label>
              <Input id="srv-name" value={name} onChange={(e) => setName(e.target.value)} placeholder="Its hostname, e.g. edge-1" maxLength={80} className="max-w-xs" autoComplete="off" />
            </li>
            <li className="space-y-1.5">
              <p>2. On that machine, paste this as root (or a user with sudo). It installs FFmpeg and the agent, connects it here and keeps it running:</p>
              <Cmd text={install} />
              <p className="text-xs text-muted-foreground">
                The token works once, until {new Date(token.expires_at).toLocaleTimeString()}.{' '}
                <button type="button" className="inline-flex items-center gap-1 underline underline-offset-2" onClick={() => void create()}><RefreshCw className="size-3" />New token</button>
              </p>
            </li>
            <li className="text-muted-foreground">3. It appears in this list within a few seconds. Nothing else to do.</li>
            <details className="text-xs text-muted-foreground">
              <summary className="cursor-pointer select-none">No systemd (a container), or the agent is already there?</summary>
              <div className="mt-2 space-y-2">
                <p>Download <code className="font-mono">streamly-agent-linux-amd64</code> or <code className="font-mono">-arm64</code> from the release, then connect it once and keep it running:</p>
                <Cmd text={manual} />
                <Cmd text="streamly-agent run" />
                {origin.startsWith('http://') && <p>This panel uses plain http, so stream keys cross the network unencrypted. Give it a domain with HTTPS (Settings → Server) for production.</p>}
              </div>
            </details>
          </ol>
        ) : <p className="text-sm text-muted-foreground">Creating a token…</p>}
      </DialogContent>
    </Dialog>
  )
}
