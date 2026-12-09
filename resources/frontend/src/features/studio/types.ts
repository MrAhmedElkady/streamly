// Mirrors internal/overlay/scene.go. The server validates everything again.

export type ElementType =
  | 'image' | 'logo' | 'watermark' | 'text' | 'background' | 'lower_third' | 'ticker'
  | 'scrolling_text' | 'clock' | 'date' | 'countdown' | 'shape' | 'frame' | 'banner'

export interface Timeline {
  in_ms: number
  out_ms: number
  loop_ms: number
  fade_in_ms: number
  fade_out_ms: number
}

export interface TextStyle {
  font_id: string
  font_size: number
  color: string
  align: 'left' | 'center' | 'right'
  valign: 'top' | 'middle' | 'bottom'
  line_height: number
  background?: { color: string; opacity: number; padding: number } | null
  outline?: { color: string; width: number } | null
  shadow?: { color: string; x: number; y: number } | null
  letter_spacing?: 0
}

export interface OverlayElement {
  id: string
  type: ElementType
  name: string
  x: number
  y: number
  width: number
  height: number
  rotation: number
  opacity: number
  visible: boolean
  locked: boolean
  z: number
  asset_id?: string | null
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  props: Record<string, any>
  timeline?: Timeline | null
}

export interface Scene {
  version: 1
  canvas: { width: number; height: number }
  elements: OverlayElement[]
}

export interface OverlayTemplate {
  id: string
  name: string
  description: string
  canvas: { width: number; height: number }
  element_count: number
  updated_at: string
  scene?: Scene
  /** After a save: what happened in each running broadcast that uses it. */
  live?: LiveApply[]
}

export interface LiveApply {
  broadcast_id: string
  name: string
  applied: boolean
  reason?: string
}

export const TEXT_TYPES: ElementType[] = ['text', 'clock', 'date', 'countdown', 'ticker', 'scrolling_text', 'banner']
export const IMAGE_TYPES: ElementType[] = ['image', 'logo', 'watermark']

export const CLOCK_FORMATS = ['HH:mm:ss', 'HH:mm', 'hh:mm a', 'hh:mm:ss a'] as const
export const DATE_FORMATS = ['YYYY-MM-DD', 'DD/MM/YYYY', 'MM/DD/YYYY', 'D MMM YYYY', 'dddd, D MMMM'] as const
