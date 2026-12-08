import { formatDistanceToNowStrict } from 'date-fns'

export function formatBitrate(kbps: number | undefined | null): string {
  if (!kbps || kbps <= 0) return '—'
  return kbps >= 1000 ? `${(kbps / 1000).toFixed(2)} Mb/s` : `${Math.round(kbps)} kb/s`
}

export function formatDuration(ms: number): string {
  if (!Number.isFinite(ms) || ms < 0) return '—'
  const s = Math.floor(ms / 1000)
  const h = Math.floor(s / 3600)
  const m = Math.floor((s % 3600) / 60)
  const sec = s % 60
  const pad = (n: number) => n.toString().padStart(2, '0')
  return h > 0 ? `${h}:${pad(m)}:${pad(sec)}` : `${pad(m)}:${pad(sec)}`
}

export function formatBytes(n: number): string {
  if (!n) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  const i = Math.min(units.length - 1, Math.floor(Math.log(n) / Math.log(1024)))
  return `${(n / 1024 ** i).toFixed(i === 0 ? 0 : 1)} ${units[i]}`
}

/**
 * Parses an API timestamp. Database times come as UTC without an offset
 * ("2026-12-08 04:19:52"); RFC 3339 values (with Z or an offset) pass through.
 */
export function parseTime(value: string): Date {
  const hasZone = /([zZ]|[+-]\d{2}:?\d{2})$/.test(value)
  return new Date(hasZone ? value : `${value.replace(' ', 'T')}Z`)
}

export function timeMs(value: string | null | undefined): number | null {
  return value ? parseTime(value).getTime() : null
}

export function timeAgo(value: string | null | undefined): string {
  if (!value) return 'never'
  return `${formatDistanceToNowStrict(parseTime(value))} ago`
}

export function resolution(w?: number, h?: number): string {
  if (!w || !h) return '—'
  return `${w}×${h}`
}
