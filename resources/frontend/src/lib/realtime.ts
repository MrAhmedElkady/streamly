// Single shared WebSocket to /ws with topic subscriptions, automatic
// reconnect (exponential backoff) and resubscription. Components use the
// useTopic hook; they never touch the socket directly.

export interface RealtimeEvent<T = unknown> {
  topic: string
  type: string
  data: T
  ts: string
  lossy?: boolean
}

type Handler = (event: RealtimeEvent) => void
type StatusListener = (status: ConnectionStatus) => void
export type ConnectionStatus = 'connecting' | 'open' | 'closed'

class RealtimeClient {
  private ws: WebSocket | null = null
  private handlers = new Map<string, Set<Handler>>()
  private statusListeners = new Set<StatusListener>()
  private reconnectListeners = new Set<() => void>()
  private attempt = 0
  private timer: number | undefined
  private wasOpen = false
  status: ConnectionStatus = 'closed'

  subscribe(topic: string, handler: Handler): () => void {
    let set = this.handlers.get(topic)
    if (!set) {
      set = new Set()
      this.handlers.set(topic, set)
      this.send({ type: 'subscribe', topic })
    }
    set.add(handler)
    this.ensureConnected()
    return () => {
      const s = this.handlers.get(topic)
      if (!s) return
      s.delete(handler)
      if (s.size === 0) {
        this.handlers.delete(topic)
        this.send({ type: 'unsubscribe', topic })
      }
    }
  }

  onStatus(listener: StatusListener): () => void {
    this.statusListeners.add(listener)
    return () => this.statusListeners.delete(listener)
  }

  /** Called after a reconnect so callers can refetch anything they missed. */
  onReconnect(listener: () => void): () => void {
    this.reconnectListeners.add(listener)
    return () => this.reconnectListeners.delete(listener)
  }

  disconnect() {
    window.clearTimeout(this.timer)
    this.handlers.clear()
    this.ws?.close()
    this.ws = null
    this.setStatus('closed')
  }

  private ensureConnected() {
    if (this.ws || this.timer !== undefined) return
    this.connect()
  }

  private connect() {
    this.timer = undefined
    const proto = window.location.protocol === 'https:' ? 'wss' : 'ws'
    const ws = new WebSocket(`${proto}://${window.location.host}/ws`)
    this.ws = ws
    this.setStatus('connecting')

    ws.onopen = () => {
      const reconnected = this.wasOpen
      this.attempt = 0
      this.wasOpen = true
      this.setStatus('open')
      for (const topic of this.handlers.keys()) this.send({ type: 'subscribe', topic })
      if (reconnected) this.reconnectListeners.forEach((l) => l())
    }
    ws.onmessage = (msg) => {
      let event: RealtimeEvent
      try {
        event = JSON.parse(msg.data)
      } catch {
        return
      }
      // Control replies (subscribed, unsubscribed, error, pong) carry a topic
      // but no timestamp; only real events have ts.
      if (!event.topic || !event.ts) return
      this.handlers.get(event.topic)?.forEach((h) => h(event))
    }
    ws.onclose = () => {
      this.ws = null
      this.setStatus('closed')
      if (this.handlers.size === 0) return
      const delay = Math.min(30_000, 500 * 2 ** this.attempt) * (0.8 + Math.random() * 0.4)
      this.attempt++
      this.timer = window.setTimeout(() => this.connect(), delay)
    }
  }

  private send(msg: object) {
    if (this.ws?.readyState === WebSocket.OPEN) this.ws.send(JSON.stringify(msg))
  }

  private setStatus(s: ConnectionStatus) {
    this.status = s
    this.statusListeners.forEach((l) => l(s))
  }
}

export const realtime = new RealtimeClient()
