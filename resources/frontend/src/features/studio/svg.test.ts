import { describe, expect, it } from 'vitest'
import { shapeSVG } from './svg'

// Same expectation as internal/overlay TestCompileGraphShape's SVG check.
describe('shapeSVG', () => {
  it('matches the Go renderer output', () => {
    expect(shapeSVG(100, 50, { shape: 'rect', fill: '#112233', fill_opacity: 1, stroke: '', stroke_width: 0, radius: 0 })).toBe(
      '<svg xmlns="http://www.w3.org/2000/svg" width="100" height="50" viewBox="0 0 100 50"><rect x="0" y="0" width="100" height="50" rx="0" fill="#112233" fill-opacity="1" stroke="none" stroke-width="0"/></svg>',
    )
  })
})
