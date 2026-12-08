import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

function response(status: number, body: unknown, headers: Record<string, string> = {}) {
  return new Response(body === null ? null : JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json', ...headers },
  })
}

describe('api client', () => {
  let fetchMock: ReturnType<typeof vi.fn>

  beforeEach(() => {
    vi.resetModules()
    fetchMock = vi.fn()
    vi.stubGlobal('fetch', fetchMock)
  })
  afterEach(() => vi.unstubAllGlobals())

  it('fetches a CSRF token before the first mutating request and sends it', async () => {
    fetchMock
      .mockResolvedValueOnce(response(200, { data: {} }, { 'X-CSRF-TOKEN': 'tok-1' }))
      .mockResolvedValueOnce(response(200, { data: { ok: true } }))
    const { api } = await import('./api')

    await expect(api.post('auth/logout')).resolves.toEqual({ ok: true })
    expect(fetchMock.mock.calls[0][0]).toBe('/api/v1/auth/csrf')
    expect(fetchMock.mock.calls[1][1].headers['X-CSRF-TOKEN']).toBe('tok-1')
  })

  it('refreshes the token and retries once on 419', async () => {
    fetchMock
      .mockResolvedValueOnce(response(200, { data: {} }, { 'X-CSRF-TOKEN': 'stale' }))
      .mockResolvedValueOnce(response(419, null))
      .mockResolvedValueOnce(response(200, { data: {} }, { 'X-CSRF-TOKEN': 'fresh' }))
      .mockResolvedValueOnce(response(200, { data: { ok: true } }))
    const { api } = await import('./api')

    await expect(api.post('auth/logout')).resolves.toEqual({ ok: true })
    expect(fetchMock.mock.calls[3][1].headers['X-CSRF-TOKEN']).toBe('fresh')
  })

  it('throws ApiError with the server envelope', async () => {
    fetchMock.mockResolvedValueOnce(
      response(422, { error: { code: 'validation_failed', message: 'Fix it', fields: { email: ['bad'] }, request_id: 'r1' } }),
    )
    const { api, ApiError } = await import('./api')

    const err = await api.get('auth/me').catch((e) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect(err).toMatchObject({ status: 422, code: 'validation_failed', fields: { email: ['bad'] }, requestId: 'r1' })
  })
})
