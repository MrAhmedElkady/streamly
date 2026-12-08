import { afterEach, describe, expect, it, vi } from 'vitest'
import { copyText, uuid } from './browser'

describe('uuid', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('works without crypto.randomUUID (plain-HTTP pages)', () => {
    const real = globalThis.crypto
    vi.stubGlobal('crypto', { getRandomValues: <T extends ArrayBufferView>(a: T) => real.getRandomValues(a as never) as T })
    const ids = new Set(Array.from({ length: 50 }, () => uuid()))
    expect(ids.size).toBe(50)
    for (const id of ids) expect(id).toMatch(/^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/)
  })
})

describe('copyText', () => {
  it('falls back to execCommand when the Clipboard API is missing', async () => {
    vi.stubGlobal('navigator', {})
    const exec = vi.fn(() => true)
    document.execCommand = exec as unknown as typeof document.execCommand
    await copyText('hello')
    expect(exec).toHaveBeenCalledWith('copy')
    vi.unstubAllGlobals()
  })
})
