import type { ApiErrorBody } from '@/types/api'

/** Error thrown for every non-2xx API response, carrying the server envelope. */
export class ApiError extends Error {
  readonly status: number
  readonly code: string
  readonly fields: Record<string, string[]>
  readonly requestId?: string

  constructor(status: number, body: Partial<ApiErrorBody>) {
    super(body.message ?? `Request failed with status ${status}`)
    this.name = 'ApiError'
    this.status = status
    this.code = body.code ?? 'http_error'
    this.fields = body.fields ?? {}
    this.requestId = body.request_id
  }
}

const CSRF_HEADER = 'X-CSRF-TOKEN'
let csrfToken: string | null = null

export function setCsrfToken(token: string | null | undefined) {
  if (token) csrfToken = token
}

async function refreshCsrf(): Promise<void> {
  const res = await fetch('/api/v1/auth/csrf', { credentials: 'same-origin' })
  setCsrfToken(res.headers.get(CSRF_HEADER))
}

/** The session's CSRF token, for plain form posts (file downloads). */
export async function csrfForForm(): Promise<string> {
  if (!csrfToken) await refreshCsrf()
  return csrfToken ?? ''
}

type Method = 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE'

async function send<T>(method: Method, path: string, body?: unknown, retried = false): Promise<T> {
  const mutating = method !== 'GET'
  if (mutating && !csrfToken) await refreshCsrf()

  const headers: Record<string, string> = { Accept: 'application/json' }
  if (body !== undefined) headers['Content-Type'] = 'application/json'
  if (mutating && csrfToken) headers[CSRF_HEADER] = csrfToken

  const res = await fetch(`/api/v1/${path.replace(/^\//, '')}`, {
    method,
    headers,
    credentials: 'same-origin',
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  setCsrfToken(res.headers.get(CSRF_HEADER))

  // 419: the session's CSRF token rotated (login, logout, expiry). Refresh once.
  if (res.status === 419 && !retried) {
    csrfToken = null
    return send<T>(method, path, body, true)
  }

  const payload = res.status === 204 ? null : await res.json().catch(() => null)
  if (!res.ok) {
    throw new ApiError(res.status, payload?.error ?? {})
  }
  const data = payload?.data
  if (data && typeof data === 'object' && 'csrf_token' in data) {
    setCsrfToken((data as { csrf_token?: string }).csrf_token)
  }
  return data as T
}

export const api = {
  get: <T>(path: string) => send<T>('GET', path),
  post: <T>(path: string, body?: unknown) => send<T>('POST', path, body ?? {}),
  put: <T>(path: string, body?: unknown) => send<T>('PUT', path, body ?? {}),
  patch: <T>(path: string, body?: unknown) => send<T>('PATCH', path, body ?? {}),
  delete: <T>(path: string) => send<T>('DELETE', path),
}
