// Mirrors internal/overlay/svg.go exactly, so the Studio shows the same
// pixels FFmpeg renders with librsvg.

const num = (v: number) => {
  const s = v.toFixed(2)
  return s.replace(/\.?0+$/, '') || '0'
}

const doc = (w: number, h: number, body: string) =>
  `<svg xmlns="http://www.w3.org/2000/svg" width="${num(w)}" height="${num(h)}" viewBox="0 0 ${num(w)} ${num(h)}">${body}</svg>`

export interface ShapeProps { shape: 'rect' | 'ellipse' | 'line'; fill: string; fill_opacity: number; stroke: string; stroke_width: number; radius: number }

export function shapeSVG(w: number, h: number, p: ShapeProps): string {
  const fill = p.fill || 'none'
  let stroke = 'none'
  let sw = p.stroke_width
  if (p.stroke && sw > 0) stroke = p.stroke
  else sw = 0
  const inset = sw / 2
  const attrs = `fill="${fill}" fill-opacity="${num(p.fill_opacity)}" stroke="${stroke}" stroke-width="${num(sw)}"`
  if (p.shape === 'ellipse') {
    return doc(w, h, `<ellipse cx="${num(w / 2)}" cy="${num(h / 2)}" rx="${num(Math.max(0, w / 2 - inset))}" ry="${num(Math.max(0, h / 2 - inset))}" ${attrs}/>`)
  }
  if (p.shape === 'line') {
    const lw = Math.max(1, sw)
    const color = p.stroke || fill
    return doc(w, h, `<line x1="0" y1="${num(h / 2)}" x2="${num(w)}" y2="${num(h / 2)}" stroke="${color}" stroke-width="${num(lw)}" stroke-opacity="${num(Math.max(p.fill_opacity, 0.0001))}"/>`)
  }
  const r = Math.min(p.radius, Math.min(w, h) / 2)
  return doc(w, h, `<rect x="${num(inset)}" y="${num(inset)}" width="${num(Math.max(0, w - sw))}" height="${num(Math.max(0, h - sw))}" rx="${num(r)}" ${attrs}/>`)
}

export const frameSVG = (w: number, h: number, p: { color: string; width: number; radius: number }) =>
  shapeSVG(w, h, { shape: 'rect', fill: '', fill_opacity: 0, stroke: p.color, stroke_width: p.width, radius: p.radius })

export const fillSVG = (w: number, h: number, color: string, opacity: number, radius = 0) =>
  shapeSVG(w, h, { shape: 'rect', fill: color, fill_opacity: opacity, stroke: '', stroke_width: 0, radius })

export function lowerThirdSVG(w: number, h: number, p: { bar_color: string; bar_opacity: number; accent_color: string; accent_width: number }) {
  let body = `<rect width="${num(w)}" height="${num(h)}" fill="${p.bar_color}" fill-opacity="${num(p.bar_opacity)}"/>`
  if (p.accent_width > 0) body += `<rect width="${num(p.accent_width)}" height="${num(h)}" fill="${p.accent_color}"/>`
  return doc(w, h, body)
}

export const svgURL = (svg: string) => `data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg)}`
