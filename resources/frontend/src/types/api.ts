// Hand-written until docs/api/openapi.yaml lands; then these are generated
// into api.gen.ts and this file re-exports them.

export interface ApiErrorBody {
  code: string
  message: string
  fields?: Record<string, string[]>
  request_id?: string
}

export interface User {
  id: string
  name: string
  email: string
  timezone: string
  preferences: Record<string, unknown>
  last_login_at: string | null
}

export interface Session {
  user: User
  roles: string[]
  permissions: string[]
  csrf_token: string
}

export interface SystemInfo {
  name: string
  env: string
  goravel_version: string
}
