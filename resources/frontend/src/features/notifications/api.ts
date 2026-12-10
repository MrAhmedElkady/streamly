import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { useTopic } from '@/hooks/use-realtime'
import { api } from '@/lib/api'

export interface AppNotification {
  id: string
  type: string
  severity: 'info' | 'warning' | 'critical'
  title: string
  body: string
  link: string | null
  created_at: string
  read: boolean
}

interface Inbox { items: AppNotification[]; unread: number }

export function useInbox() {
  const qc = useQueryClient()
  useTopic<AppNotification>('notifications', (e) => {
    if (e.type !== 'notification.new') return
    qc.setQueryData<Inbox>(['notifications'], (cur) => cur ? { items: [{ ...e.data, read: false }, ...cur.items].slice(0, 50), unread: cur.unread + 1 } : cur)
    const show = e.data.severity === 'critical' ? toast.error : e.data.severity === 'warning' ? toast.warning : toast.info
    show(e.data.title, { description: e.data.body?.slice(0, 160) })
  })
  return useQuery({
    queryKey: ['notifications'],
    queryFn: async () => {
      const res = await fetch('/api/v1/notifications', { credentials: 'same-origin' })
      const body = await res.json()
      return { items: body.data ?? [], unread: body.meta?.unread ?? 0 } as Inbox
    },
  })
}

export function useMarkRead() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api.post(`notifications/${id}/read`),
    onSuccess: (_, id) => qc.setQueryData<Inbox>(['notifications'], (cur) => cur && ({
      items: cur.items.map((n) => (id === 'all' || n.id === id ? { ...n, read: true } : n)),
      unread: id === 'all' ? 0 : Math.max(0, cur.unread - (cur.items.find((n) => n.id === id && !n.read) ? 1 : 0)),
    })),
  })
}

export interface Channel {
  id: string
  type: 'email' | 'telegram' | 'webhook'
  name: string
  hint: string
  enabled: boolean
  events: string[]
  throttle_seconds: number
  last_error: string | null
  last_sent_at: string | null
  /** Staff: every account's events, not only their own. */
  all_accounts: boolean
}

export interface EventType { type: string; label: string; severity: string; staff: boolean }

export interface ChannelsMeta {
  events: EventType[]
  /** The user sees every account (staff). */
  staff: boolean
  mail_configured: boolean
  /** A Streamly Telegram bot is set up: channels may leave the bot token empty. */
  telegram_bot: boolean
}

export function useChannels() {
  return useQuery({
    queryKey: ['notification-channels'],
    queryFn: async () => {
      const res = await fetch('/api/v1/notification-channels', { credentials: 'same-origin' })
      if (!res.ok) throw new Error('Could not load channels')
      const body = await res.json()
      return { channels: body.data as Channel[], ...(body.meta as ChannelsMeta) }
    },
  })
}

export function useChannelMutations() {
  const qc = useQueryClient()
  const done = () => qc.invalidateQueries({ queryKey: ['notification-channels'] })
  return {
    save: useMutation({
      mutationFn: ({ id, ...body }: { id?: string; type?: string; name: string; config?: unknown; events: string[]; throttle_seconds: number; enabled?: boolean }) =>
        id ? api.put<Channel>(`notification-channels/${id}`, body) : api.post<Channel>('notification-channels', body),
      onSuccess: done,
    }),
    remove: useMutation({ mutationFn: (id: string) => api.delete(`notification-channels/${id}`), onSuccess: done }),
    test: useMutation({ mutationFn: (id: string) => api.post<{ ok: boolean; message: string }>(`notification-channels/${id}/test`), onSettled: done }),
  }
}
