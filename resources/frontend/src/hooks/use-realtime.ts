import { useQueryClient } from '@tanstack/react-query'
import { useEffect, useRef, useState, useSyncExternalStore } from 'react'
import { useSession } from '@/features/auth/api'
import { realtime, type ConnectionStatus, type RealtimeEvent } from '@/lib/realtime'

// Topics that carry every account's events. Staff subscribe to them as is;
// a customer gets their own copy ("overview:<user id>").
const SCOPED_TOPICS = new Set(['overview', 'notifications', 'sources', 'media'])

/** Subscribe to a topic for the lifetime of the component. */
export function useTopic<T = unknown>(name: string | null, onEvent: (event: RealtimeEvent<T>) => void) {
  const ref = useRef(onEvent)
  ref.current = onEvent
  const session = useSession().data
  const topic = name && SCOPED_TOPICS.has(name)
    ? (session ? (session.account?.all_accounts ? name : `${name}:${session.account?.tenant_id || session.user.id}`) : null)
    : name
  useEffect(() => {
    if (!topic) return
    return realtime.subscribe(topic, (e) => ref.current(e as RealtimeEvent<T>))
  }, [topic])
}

export function useConnectionStatus(): ConnectionStatus {
  return useSyncExternalStore(
    (cb) => realtime.onStatus(cb),
    () => realtime.status,
  )
}

/** Refetch everything after the socket reconnects, to cover missed events. */
export function useRefetchOnReconnect() {
  const qc = useQueryClient()
  useEffect(() => realtime.onReconnect(() => qc.invalidateQueries()), [qc])
}

/** Re-render every `ms` (for uptime counters). */
export function useNow(ms = 1000) {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    const id = window.setInterval(() => setNow(Date.now()), ms)
    return () => window.clearInterval(id)
  }, [ms])
  return now
}
