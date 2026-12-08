import { useLayoutEffect, useRef, useState, type CSSProperties, type ReactNode } from 'react'
import { fontFamilyFor } from '@/features/media/api'
import type { MediaAsset } from '@/types/api'
import { fadeAt, visibleAt } from './store'
import { fillSVG, frameSVG, lowerThirdSVG, shapeSVG, svgURL, type ShapeProps } from './svg'
import type { OverlayElement, TextStyle } from './types'

// Renders one element in canvas pixels. Layout mirrors internal/overlay/compile.go
// (drawtext text_align inside boxw×boxh, lower-third split at 58%, SVG shapes).

function textCSS(st: TextStyle): CSSProperties {
  const css: CSSProperties = {
    fontFamily: st.font_id ? `"${fontFamilyFor(st.font_id)}", sans-serif` : 'sans-serif',
    fontSize: st.font_size,
    color: st.color,
    lineHeight: st.line_height || 1.2,
    textAlign: st.align || 'center',
    whiteSpace: 'pre-wrap',
    overflowWrap: 'normal',
  }
  if (st.outline?.width) {
    css.WebkitTextStroke = `${st.outline.width * 2}px ${st.outline.color}`
    css.paintOrder = 'stroke fill'
  }
  if (st.shadow && (st.shadow.x || st.shadow.y)) css.textShadow = `${st.shadow.x}px ${st.shadow.y}px 0 ${st.shadow.color}`
  return css
}

const justify = { top: 'flex-start', middle: 'center', bottom: 'flex-end' } as const
const alignItems = { left: 'flex-start', center: 'center', right: 'flex-end' } as const

/** A text box like drawtext with boxw/boxh and text_align. */
function TextBox({ st, x = 0, y = 0, w, h, children }: { st: TextStyle; x?: number; y?: number; w: number; h: number; children: ReactNode }) {
  const bg = st.background && st.background.opacity > 0 ? st.background : null
  return (
    <div style={{ position: 'absolute', left: x, top: y, width: w, height: h, display: 'flex', flexDirection: 'column',
      justifyContent: justify[st.valign || 'middle'], alignItems: alignItems[st.align || 'center'] }}>
      {bg && <div style={{ position: 'absolute', inset: -bg.padding, background: bg.color, opacity: bg.opacity }} />}
      <div dir="auto" style={{ ...textCSS(st), position: 'relative', maxWidth: '100%' }}>{children}</div>
    </div>
  )
}

function SvgLayer({ svg }: { svg: string }) {
  return <img src={svgURL(svg)} alt="" draggable={false} style={{ position: 'absolute', inset: 0, width: '100%', height: '100%' }} />
}

function zoned(tz: string, opts: Intl.DateTimeFormatOptions, now: Date) {
  try {
    return new Intl.DateTimeFormat('en-GB', { ...opts, timeZone: tz }).formatToParts(now)
  } catch {
    return new Intl.DateTimeFormat('en-GB', opts).formatToParts(now)
  }
}

export function formatClock(format: string, tz: string, now: Date): string {
  const p = Object.fromEntries(zoned(tz, { hour: '2-digit', minute: '2-digit', second: '2-digit', hourCycle: 'h23' }, now).map((x) => [x.type, x.value]))
  const h12 = ((Number(p.hour) + 11) % 12) + 1
  const ampm = Number(p.hour) >= 12 ? 'PM' : 'AM'
  switch (format) {
    case 'HH:mm': return `${p.hour}:${p.minute}`
    case 'hh:mm a': return `${String(h12).padStart(2, '0')}:${p.minute} ${ampm}`
    case 'hh:mm:ss a': return `${String(h12).padStart(2, '0')}:${p.minute}:${p.second} ${ampm}`
    default: return `${p.hour}:${p.minute}:${p.second}`
  }
}

export function formatDate(format: string, tz: string, now: Date): string {
  const p = Object.fromEntries(zoned(tz, { year: 'numeric', month: '2-digit', day: '2-digit', weekday: 'long' }, now).map((x) => [x.type, x.value]))
  const monthShort = zoned(tz, { month: 'short' }, now)[0].value
  const monthLong = zoned(tz, { month: 'long' }, now)[0].value
  const day = String(Number(p.day))
  switch (format) {
    case 'DD/MM/YYYY': return `${p.day}/${p.month}/${p.year}`
    case 'MM/DD/YYYY': return `${p.month}/${p.day}/${p.year}`
    case 'D MMM YYYY': return `${day} ${monthShort} ${p.year}`
    case 'dddd, D MMMM': return `${p.weekday}, ${day} ${monthLong}`
    default: return `${p.year}-${p.month}-${p.day}`
  }
}

function formatCountdown(remainingSec: number, format: string): string {
  const r = Math.max(0, Math.floor(remainingSec))
  const pad = (n: number) => String(n).padStart(2, '0')
  if (format === 'hh:mm:ss') return `${pad(Math.floor(r / 3600))}:${pad(Math.floor(r / 60) % 60)}:${pad(r % 60)}`
  return `${pad(Math.floor(r / 60))}:${pad(r % 60)}`
}

function Ticker({ st, text, speed, w, t }: { st: TextStyle; text: string; speed: number; w: number; t: number }) {
  const ref = useRef<HTMLSpanElement>(null)
  const [tw, setTw] = useState(0)
  useLayoutEffect(() => { setTw(ref.current?.offsetWidth ?? 0) }, [text, st.font_size, st.font_id])
  const x = w - (((t / 1000) * speed) % (w + tw || 1))
  return (
    <div style={{ position: 'absolute', inset: 0, overflow: 'hidden' }}>
      <span ref={ref} dir="auto" style={{ ...textCSS(st), position: 'absolute', left: x, top: '50%', transform: 'translateY(-50%)', whiteSpace: 'pre' }}>
        {text.replace(/\n/g, ' ')}
      </span>
    </div>
  )
}

export function ElementView({ el, t, assets, startedAt }: { el: OverlayElement; t: number; assets: Map<string, MediaAsset>; startedAt: number }) {
  const p = el.props
  const w = el.width
  const h = el.height
  const now = new Date(startedAt + t)
  let content: ReactNode = null

  switch (el.type) {
    case 'image': case 'logo': case 'watermark': case 'background': {
      if (el.type === 'background' && !el.asset_id) {
        content = <SvgLayer svg={fillSVG(w, h, p.color, p.opacity)} />
        break
      }
      const a = el.asset_id ? assets.get(el.asset_id) : undefined
      const fit = el.type === 'background' ? 'cover' : p.fit === 'stretch' ? 'fill' : p.fit || 'contain'
      content = a
        ? <img src={a.file_url} alt="" draggable={false} style={{ position: 'absolute', inset: 0, width: '100%', height: '100%', objectFit: fit as CSSProperties['objectFit'] }} />
        : <div className="grid h-full w-full place-items-center border border-dashed border-white/40 bg-white/5 text-[28px] text-white/60">Choose an image</div>
      break
    }
    case 'shape': content = <SvgLayer svg={shapeSVG(w, h, p as ShapeProps)} />; break
    case 'frame': content = <SvgLayer svg={frameSVG(w, h, p as { color: string; width: number; radius: number })} />; break
    case 'text': content = <TextBox st={p as TextStyle} w={w} h={h}>{p.text}</TextBox>; break
    case 'clock': content = <TextBox st={p as TextStyle} w={w} h={h}>{formatClock(p.format, p.timezone, now)}</TextBox>; break
    case 'date': content = <TextBox st={p as TextStyle} w={w} h={h}>{formatDate(p.format, p.timezone, now)}</TextBox>; break
    case 'countdown': {
      const remaining = (new Date(p.target).getTime() - startedAt) / 1000 - t / 1000
      content = <TextBox st={p as TextStyle} w={w} h={h}>{remaining > 0 || !p.finished_text ? formatCountdown(remaining, p.format) : p.finished_text}</TextBox>
      break
    }
    case 'ticker': case 'scrolling_text':
      content = (
        <>
          {el.type === 'ticker' && <SvgLayer svg={fillSVG(w, h, p.band_color, p.band_opacity)} />}
          <Ticker st={p as TextStyle} text={p.text} speed={p.speed} w={w} t={t} />
        </>
      )
      break
    case 'banner':
      content = (
        <>
          <SvgLayer svg={fillSVG(w, h, p.bg_color, p.bg_opacity, p.radius)} />
          <TextBox st={p as TextStyle} w={w} h={h}>{p.text}</TextBox>
        </>
      )
      break
    case 'lower_third': {
      const pad = (p.padding ?? 0) + (p.accent_width ?? 0)
      const innerW = w - pad - (p.padding ?? 0)
      const titleH = p.subtitle ? Math.floor((h * 58) / 100) : h
      content = (
        <>
          <SvgLayer svg={lowerThirdSVG(w, h, p as { bar_color: string; bar_opacity: number; accent_color: string; accent_width: number })} />
          <TextBox st={p.title_style} x={pad} y={0} w={innerW} h={titleH}>{p.title}</TextBox>
          {p.subtitle && <TextBox st={p.subtitle_style} x={pad} y={titleH} w={innerW} h={h - titleH}>{p.subtitle}</TextBox>}
        </>
      )
      break
    }
  }

  const shown = visibleAt(el, t)
  return (
    <div style={{
      position: 'absolute', left: el.x, top: el.y, width: w, height: h, overflow: 'hidden',
      transform: el.rotation ? `rotate(${el.rotation}deg)` : undefined,
      opacity: shown ? el.opacity * fadeAt(el, t) : 0.12,
      outline: shown ? undefined : '3px dashed rgba(255,255,255,0.6)',
    }}>
      {content}
    </div>
  )
}
