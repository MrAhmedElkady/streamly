import { describe, expect, it, vi } from 'vitest'

class FakeWS {
  static last: FakeWS
  readyState = 1
  onopen?: () => void
  onmessage?: (m: { data: string }) => void
  onclose?: () => void
  sent: string[] = []
  constructor() { FakeWS.last = this; setTimeout(() => this.onopen?.(), 0) }
  send(s: string) { this.sent.push(s) }
  close() {}
}

describe('realtime client', () => {
  it('ignores control replies and delivers events', async () => {
    vi.stubGlobal('WebSocket', Object.assign(FakeWS, { OPEN: 1 }))
    const { realtime } = await import('./realtime')
    const handler = vi.fn()
    realtime.subscribe('broadcast:abc:logs', handler)
    await new Promise((r) => setTimeout(r, 5))
    FakeWS.last.onmessage?.({ data: JSON.stringify({ type: 'subscribed', topic: 'broadcast:abc:logs' }) })
    expect(handler).not.toHaveBeenCalled()
    FakeWS.last.onmessage?.({ data: JSON.stringify({ type: 'run.logs', topic: 'broadcast:abc:logs', data: { lines: [] }, ts: '2026-01-01T00:00:00Z' }) })
    expect(handler).toHaveBeenCalledTimes(1)
    vi.unstubAllGlobals()
  })
})
