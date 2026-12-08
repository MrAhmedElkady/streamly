import { describe, expect, it } from 'vitest'
import { fadeAt, useStudio, visibleAt } from './store'
import type { OverlayElement, Scene } from './types'

const el = (patch: Partial<OverlayElement> = {}): OverlayElement => ({
  id: 'a', type: 'shape', name: 'A', x: 0, y: 0, width: 10, height: 10, rotation: 0, opacity: 1, visible: true, locked: false, z: 0, props: {}, ...patch,
})

describe('timeline', () => {
  it('mirrors the compiler enable expression', () => {
    expect(visibleAt(el(), 99999)).toBe(true)
    const shown = el({ timeline: { in_ms: 2000, out_ms: 5000, loop_ms: 0, fade_in_ms: 0, fade_out_ms: 0 } })
    expect(visibleAt(shown, 1000)).toBe(false)
    expect(visibleAt(shown, 3000)).toBe(true)
    expect(visibleAt(shown, 6000)).toBe(false)
    const loop = el({ timeline: { in_ms: 1000, out_ms: 2000, loop_ms: 4000, fade_in_ms: 0, fade_out_ms: 0 } })
    expect(visibleAt(loop, 1500)).toBe(true)
    expect(visibleAt(loop, 3000)).toBe(false)
    expect(visibleAt(loop, 5500)).toBe(true)
  })
  it('fades in and out', () => {
    const e = el({ timeline: { in_ms: 0, out_ms: 10000, loop_ms: 0, fade_in_ms: 1000, fade_out_ms: 1000 } })
    expect(fadeAt(e, 500)).toBeCloseTo(0.5)
    expect(fadeAt(e, 5000)).toBe(1)
    expect(fadeAt(e, 9500)).toBeCloseTo(0.5)
  })
})

describe('history', () => {
  it('undoes and redoes committed changes only', () => {
    const scene: Scene = { version: 1, canvas: { width: 1920, height: 1080 }, elements: [el()] }
    const s = useStudio.getState()
    s.load(scene, 'T')
    s.updateElement('a', { x: 50 })
    s.checkpoint()
    s.updateElement('a', { x: 60 }, false)
    s.updateElement('a', { x: 70 }, false)
    expect(useStudio.getState().scene?.elements[0].x).toBe(70)
    useStudio.getState().undo()
    expect(useStudio.getState().scene?.elements[0].x).toBe(50)
    useStudio.getState().undo()
    expect(useStudio.getState().scene?.elements[0].x).toBe(0)
    useStudio.getState().redo()
    expect(useStudio.getState().scene?.elements[0].x).toBe(50)
  })
})
