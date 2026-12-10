import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Bot, ExternalLink, Loader2, Send } from 'lucide-react'
import { useEffect, useState } from 'react'
import { toast } from 'sonner'
import { ConfirmDialog } from '@/components/ConfirmDialog'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { api, ApiError } from '@/lib/api'
import { timeAgo } from '@/lib/format'

interface TelegramLink { id: string; chat_id: number; username: string; first_name: string; created_at: string }
interface TelegramState { configured: boolean; username: string; can_manage: boolean; links: TelegramLink[] }
interface LinkCode { code: string; url: string; expires_at: string }

const key = ['telegram'] as const

export function TelegramSettings() {
  const qc = useQueryClient()
  const state = useQuery({ queryKey: key, queryFn: () => api.get<TelegramState>('telegram') })
  const [code, setCode] = useState<LinkCode | null>(null)
  const makeCode = useMutation({
    mutationFn: () => api.post<LinkCode>('telegram/link'),
    onSuccess: setCode,
    onError: (e) => toast.error(e.message),
  })
  const unlink = useMutation({
    mutationFn: (id: string) => api.delete(`telegram/links/${id}`),
    onSuccess: () => { toast.success('Chat unlinked'); qc.invalidateQueries({ queryKey: key }) },
  })
  const data = state.data

  return (
    <div className="max-w-4xl space-y-4">
      {data?.can_manage && <BotCard state={data} />}

      <section className="rounded-lg border border-border bg-surface">
        <div className="flex flex-wrap items-center justify-between gap-3 border-b border-border px-5 py-4">
          <div className="min-w-0">
            <h2 className="font-medium">Your Telegram</h2>
            <p className="text-[0.8125rem] text-muted-foreground">
              Link your Telegram to see what's on air, start and stop your broadcasts from the chat, and get your alerts there.
            </p>
          </div>
          <Button onClick={() => makeCode.mutate()} disabled={!data?.configured || makeCode.isPending}>
            {makeCode.isPending ? <Loader2 className="animate-spin" /> : <Send />} Link Telegram
          </Button>
        </div>
        {!data?.configured && (
          <p className="px-5 py-4 text-sm text-muted-foreground">
            {data?.can_manage ? 'Add the bot token above first.' : 'The Streamly bot isn’t set up on this server yet. Ask the account owner.'}
          </p>
        )}
        {data?.configured && data.links.length === 0 && <p className="px-5 py-4 text-sm text-muted-foreground">No chat linked yet.</p>}
        {data?.links.map((l) => (
          <div key={l.id} className="flex flex-wrap items-center gap-x-6 gap-y-1 border-b border-border px-5 py-3 last:border-b-0">
            <div className="min-w-0 flex-1">
              <p className="font-medium">{l.username ? `@${l.username}` : l.first_name || `Chat ${l.chat_id}`}</p>
              <p className="text-xs text-muted-foreground">Linked {timeAgo(l.created_at)}</p>
            </div>
            <ConfirmDialog
              trigger={<Button variant="ghost" size="sm" className="text-status-fail">Unlink</Button>}
              title="Unlink this chat?"
              description="The bot stops answering there. Its alert channel stays in Notifications until you delete it."
              confirmLabel="Unlink"
              destructive
              onConfirm={() => unlink.mutate(l.id)}
            />
          </div>
        ))}
      </section>

      <LinkDialog code={code} botName={data?.username ?? ''} linkedBefore={data?.links.length ?? 0} onClose={() => setCode(null)} />
    </div>
  )
}

function BotCard({ state }: { state: TelegramState }) {
  const qc = useQueryClient()
  const [token, setToken] = useState('')
  const save = useMutation({
    mutationFn: (t: string) => api.put<{ configured: boolean; username: string }>('telegram/bot', { token: t }),
    onSuccess: (r) => {
      setToken('')
      toast.success(r.configured ? `Connected to @${r.username}` : 'Bot removed')
      qc.invalidateQueries({ queryKey: key })
      qc.invalidateQueries({ queryKey: ['notification-channels'] })
    },
    onError: (e) => toast.error(e instanceof ApiError ? (Object.values(e.fields)[0]?.[0] ?? e.message) : e.message),
  })
  return (
    <section className="rounded-lg border border-border bg-surface px-5 py-4">
      <div className="flex items-start gap-3">
        <Bot className="mt-0.5 size-5 shrink-0 text-muted-foreground" />
        <div className="min-w-0 flex-1 space-y-3">
          <div>
            <h2 className="font-medium">Streamly bot</h2>
            <p className="text-[0.8125rem] text-muted-foreground">
              One bot for everyone on this server. Create it with @BotFather (/newbot) and paste its token. Every account then links its own chat; the bot only shows each person their own broadcasts.
            </p>
          </div>
          {state.configured && (
            <p className="text-sm">
              Connected{state.username ? <> as <a className="text-brand hover:underline" href={`https://t.me/${state.username}`} target="_blank" rel="noreferrer">@{state.username}</a></> : ' (connecting…)'}
            </p>
          )}
          <form className="flex flex-wrap gap-2" onSubmit={(e) => { e.preventDefault(); if (token.trim()) save.mutate(token.trim()) }}>
            <Label htmlFor="bot-token" className="sr-only">Bot token</Label>
            <Input id="bot-token" type="password" autoComplete="off" className="min-w-0 flex-1 basis-64"
              placeholder={state.configured ? 'Paste a new token to replace it' : '123456:ABC… from @BotFather'} value={token} onChange={(e) => setToken(e.target.value)} />
            <Button type="submit" disabled={!token.trim() || save.isPending}>{save.isPending && <Loader2 className="animate-spin" />} Save</Button>
            {state.configured && (
              <ConfirmDialog
                trigger={<Button type="button" variant="outline">Remove</Button>}
                title="Remove the Streamly bot?"
                description="The bot stops answering, and Telegram alerts that use it stop until a bot is added again."
                confirmLabel="Remove bot"
                destructive
                onConfirm={() => save.mutate('')}
              />
            )}
          </form>
        </div>
      </div>
    </section>
  )
}

function LinkDialog({ code, botName, linkedBefore, onClose }: { code: LinkCode | null; botName: string; linkedBefore: number; onClose: () => void }) {
  const qc = useQueryClient()
  // While the dialog is open, look for the new link every 3 seconds.
  const poll = useQuery({ queryKey: key, queryFn: () => api.get<TelegramState>('telegram'), refetchInterval: code ? 3000 : false, enabled: !!code })
  const linked = !!code && (poll.data?.links.length ?? 0) > linkedBefore
  useEffect(() => {
    if (linked) {
      toast.success('Telegram linked')
      qc.invalidateQueries({ queryKey: ['notification-channels'] })
      onClose()
    }
  }, [linked, onClose, qc])
  return (
    <Dialog open={!!code} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="bg-popover sm:max-w-md">
        <DialogHeader>
          <DialogTitle>Link your Telegram</DialogTitle>
          <DialogDescription>Open the bot and press Start. The link works once, for 15 minutes.</DialogDescription>
        </DialogHeader>
        {code && (
          <div className="space-y-4">
            {code.url && (
              <Button asChild className="w-full"><a href={code.url} target="_blank" rel="noreferrer"><ExternalLink /> Open @{botName} in Telegram</a></Button>
            )}
            <p className="text-sm text-muted-foreground">
              Or send this to {botName ? `@${botName}` : 'the bot'}:
            </p>
            <pre className="select-all rounded-md bg-muted p-3 text-center font-mono text-sm">/start {code.code}</pre>
            <p className="flex items-center gap-2 text-xs text-muted-foreground"><Loader2 className="size-3.5 animate-spin" /> Waiting for Telegram…</p>
          </div>
        )}
        <DialogFooter><Button variant="outline" onClick={onClose}>Close</Button></DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
