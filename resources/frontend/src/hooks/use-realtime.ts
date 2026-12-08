import { useQueryClient } from '@tanstack/react-query'
import { useEffect, useRef, useState, useSyncExternalStore } from 'react'
import { realtime, type ConnectionStatus, type RealtimeEvent } from '@/lib/realtime'

/** Subscribe to a topic for the lifetime of the component. */
export function useTopic<T = unknown>(topic: string | null, onEvent: (event: RealtimeEvent<T>) => void) {
  const ref = useRef(onEvent)
  ref.current = onEvent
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
