import { describe, expect, it } from 'vitest'
import { applyPreferences } from './preferences'

describe('applyPreferences', () => {
  it('sets theme class, accent and density on <html>', () => {
    applyPreferences({ theme: 'light', accent: 'teal', density: 'compact' })
    const root = document.documentElement
    expect(root.classList.contains('light')).toBe(true)
    expect(root.classList.contains('dark')).toBe(false)
    expect(root.dataset.accent).toBe('teal')
    expect(root.dataset.density).toBe('compact')
  })
})
