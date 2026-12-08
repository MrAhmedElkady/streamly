import { Check, Copy, Plus } from 'lucide-react'
import { useState } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { useCan } from '@/features/auth/api'
import { api } from '@/lib/api'
import { copyText } from '@/lib/browser'

/** Creates a single-use enrollment token and shows the agent commands. */
export function AddServerDialog() {
  const can = useCan('servers.manage')
  const [open, setOpen] = useState(false)
  const [token, setToken] = useState<{ token: string; expires_at: string } | null>(null)
  const [copied, setCopied] = useState<string | null>(null)
  if (!can) return null
  // In development the SPA runs on Vite (:5173) and agents talk to Goravel (:3000).
  const origin = import.meta.env.DEV ? window.location.origin.replace(':5173', ':3000') : window.location.origin
  const enroll = token ? `./streamly-agent enroll --server ${origin} --token ${token.token} --name edge-1` : ''
  const run = './streamly-agent run'
  const create = async () => {
    try {
      setToken(await api.post('servers/enrollment-tokens'))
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
    <Dialog open={open} onOpenChange={(o) => { setOpen(o); if (!o) setToken(null) }}>
      <Button onClick={() => { setOpen(true); create() }}><Plus /> Add server</Button>
      <DialogContent className="bg-popover sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>Add a remote server</DialogTitle>
          <DialogDescription>
            Copy the <code className="font-mono text-xs">streamly-agent</code> binary to the server (it needs FFmpeg, not a database), then run these commands there. The server connects out to this
            installation, so it needs no open ports.
          </DialogDescription>
        </DialogHeader>
        {token ? (
          <ol className="space-y-4 text-sm">
            <li className="space-y-1.5"><p>1. Enroll it. The token works once and expires at {new Date(token.expires_at).toLocaleTimeString()}.</p><Cmd text={enroll} /></li>
            <li className="space-y-1.5"><p>2. Start the agent (run it as a service with systemd in production).</p><Cmd text={run} /></li>
            <li className="text-muted-foreground">The server appears in this list within a few seconds. Use https for the server URL in production: stream keys travel over this connection.</li>
          </ol>
        ) : <p className="text-sm text-muted-foreground">Creating a token…</p>}
      </DialogContent>
    </Dialog>
  )
}
