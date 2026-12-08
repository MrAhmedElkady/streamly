import { describe, expect, it } from 'vitest'
import { formatBitrate, formatBytes, formatDuration } from './format'

describe('format', () => {
  it('formats bitrate', () => {
    expect(formatBitrate(0)).toBe('—')
    expect(formatBitrate(850.4)).toBe('850 kb/s')
    expect(formatBitrate(4512.3)).toBe('4.51 Mb/s')
  })
  it('formats duration', () => {
    expect(formatDuration(65_000)).toBe('01:05')
    expect(formatDuration(3_725_000)).toBe('1:02:05')
  })
  it('formats bytes', () => {
    expect(formatBytes(1536)).toBe('1.5 KB')
  })
})

describe('parseTime', () => {
  it('treats offset-less API timestamps as UTC', async () => {
    const { parseTime } = await import('./format')
    expect(parseTime('2026-12-08 04:19:52').toISOString()).toBe('2026-12-08T04:19:52.000Z')
    expect(parseTime('2026-12-08T04:19:52Z').toISOString()).toBe('2026-12-08T04:19:52.000Z')
    expect(parseTime('2026-12-08T06:19:52+02:00').toISOString()).toBe('2026-12-08T04:19:52.000Z')
  })
})
