import { Clapperboard, Clock, CalendarDays, Frame, Image, ImagePlus, Megaphone, PanelBottom, Rows3, ScrollText, Shapes, Square, Stamp, Timer, Type } from 'lucide-react'
import type { ElementType, OverlayElement, TextStyle } from './types'
import { uuid } from '@/lib/browser'

export const ELEMENT_LABELS: Record<ElementType, { label: string; icon: typeof Type; hint: string }> = {
  text: { label: 'Text', icon: Type, hint: 'A line or paragraph of text' },
  lower_third: { label: 'Lower third', icon: PanelBottom, hint: 'Name and title bar' },
  ticker: { label: 'News ticker', icon: Rows3, hint: 'Scrolling text on a band' },
  scrolling_text: { label: 'Scrolling text', icon: ScrollText, hint: 'Scrolling text, no band' },
  banner: { label: 'Banner', icon: Megaphone, hint: 'Text on a colored box' },
  clock: { label: 'Clock', icon: Clock, hint: 'Current time' },
  date: { label: 'Date', icon: CalendarDays, hint: "Today's date" },
  countdown: { label: 'Countdown', icon: Timer, hint: 'Time left to a moment' },
  logo: { label: 'Logo', icon: Stamp, hint: 'An image, kept in proportion' },
  image: { label: 'Image', icon: Image, hint: 'Any image from the media library' },
  watermark: { label: 'Watermark', icon: ImagePlus, hint: 'A faint image in a corner' },
  shape: { label: 'Shape', icon: Shapes, hint: 'Rectangle, ellipse or line' },
  frame: { label: 'Border', icon: Frame, hint: 'An outline around the picture' },
  background: { label: 'Background', icon: Square, hint: 'A color or image layer' },
}

export const ADD_ORDER: ElementType[] = ['text', 'lower_third', 'ticker', 'banner', 'clock', 'date', 'countdown', 'logo', 'image', 'watermark', 'shape', 'frame', 'background', 'scrolling_text']

export function textStyle(fontId: string, size: number, align: TextStyle['align'] = 'left'): TextStyle {
  return { font_id: fontId, font_size: size, color: '#FFFFFF', align, valign: 'middle', line_height: 1.2, background: null, outline: null, shadow: null }
}

export const newId = () => uuid()

/** A new element with sensible defaults, placed relative to the canvas. */
export function createElement(type: ElementType, canvas: { width: number; height: number }, fontId: string, z: number): OverlayElement {
  const W = canvas.width
  const H = canvas.height
  const s = W / 1920 // scale defaults to the canvas size
  const base = { id: newId(), type, name: ELEMENT_LABELS[type].label, rotation: 0, opacity: 1, visible: true, locked: false, z, asset_id: null, timeline: null }
  const r = (v: number) => Math.round(v * s)
  switch (type) {
    case 'text':
      return { ...base, x: r(120), y: r(120), width: r(700), height: r(90), props: { ...textStyle(fontId, r(56)), text: 'Your text', } }
    case 'lower_third':
      return { ...base, name: 'Lower third', x: r(96), y: H - r(260), width: r(820), height: r(140),
        props: { title: 'Guest name', subtitle: 'Title or topic', title_style: textStyle(fontId, r(52)), subtitle_style: { ...textStyle(fontId, r(32)), color: '#C9CED4' },
          bar_color: '#17191C', bar_opacity: 0.88, accent_color: '#7A9EF0', accent_width: r(10), padding: r(32) } }
    case 'ticker':
      return { ...base, x: 0, y: H - r(72), width: W, height: r(72),
        props: { ...textStyle(fontId, r(36)), text: 'Breaking news goes here', speed: r(140), band_color: '#0F1520', band_opacity: 0.92 } }
    case 'scrolling_text':
      return { ...base, x: 0, y: r(40), width: W, height: r(64), props: { ...textStyle(fontId, r(36)), text: 'Scrolling text', speed: r(120), band_color: '#000000', band_opacity: 0 } }
    case 'banner':
      return { ...base, x: r(96), y: r(96), width: r(520), height: r(96),
        props: { ...textStyle(fontId, r(44), 'center'), text: 'Coming up next', bg_color: '#7A9EF0', bg_opacity: 1, radius: r(12) } }
    case 'clock':
      return { ...base, x: W - r(320), y: r(60), width: r(240), height: r(72), props: { ...textStyle(fontId, r(48), 'center'), format: 'HH:mm', timezone: Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC' } }
    case 'date':
      return { ...base, x: W - r(420), y: r(140), width: r(340), height: r(60), props: { ...textStyle(fontId, r(32), 'right'), format: 'D MMM YYYY', timezone: Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC' } }
    case 'countdown': {
      const target = new Date(Date.now() + 30 * 60_000)
      target.setSeconds(0, 0)
      return { ...base, x: r(760), y: r(440), width: r(400), height: r(140), props: { ...textStyle(fontId, r(96), 'center'), target: target.toISOString().replace(/\.\d+Z$/, 'Z'), format: 'mm:ss', finished_text: "We're live" } }
    }
    case 'logo':
      return { ...base, x: W - r(300), y: r(60), width: r(220), height: r(120), props: { fit: 'contain' } }
    case 'image':
      return { ...base, x: r(200), y: r(200), width: r(640), height: r(360), props: { fit: 'contain' } }
    case 'watermark':
      return { ...base, opacity: 0.4, x: W - r(260), y: H - r(160), width: r(200), height: r(100), props: { fit: 'contain' } }
    case 'shape':
      return { ...base, x: r(160), y: r(160), width: r(320), height: r(180), props: { shape: 'rect', fill: '#7A9EF0', fill_opacity: 1, stroke: '', stroke_width: 0, radius: r(16) } }
    case 'frame':
      return { ...base, x: r(24), y: r(24), width: W - r(48), height: H - r(48), props: { color: '#FFFFFF', width: r(8), radius: r(16) } }
    case 'background':
      return { ...base, x: 0, y: 0, width: W, height: H, props: { color: '#000000', opacity: 0.35 } }
  }
}

export const STUDIO_ICON = Clapperboard
