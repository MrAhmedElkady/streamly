import { AlignCenter, AlignLeft, AlignRight, AlignVerticalJustifyCenter, AlignVerticalJustifyEnd, AlignVerticalJustifyStart } from 'lucide-react'
import { Switch } from '@/components/ui/switch'
import { ELEMENT_LABELS } from './defaults'
import { AssetPicker, Choice, ColorField, Field, FontSelect, NumberField, scriptsOf, Section, TextField } from './fields'
import { useStudio } from './store'
import { CLOCK_FORMATS, DATE_FORMATS, type OverlayElement, type TextStyle, type Timeline } from './types'

const TIMEZONES = (() => {
  try {
    return (Intl as unknown as { supportedValuesOf: (k: string) => string[] }).supportedValuesOf('timeZone')
  } catch {
    return ['UTC', 'Africa/Cairo', 'Europe/London', 'America/New_York']
  }
})()

function Select({ value, options, onChange }: { value: string; options: readonly string[]; onChange: (v: string) => void }) {
  return (
    <select value={value} onChange={(e) => onChange(e.target.value)}
      className="h-8 w-full rounded-md border border-input bg-surface-sunken/60 px-2 text-xs outline-none focus-visible:border-ring">
      {options.map((o) => <option key={o} value={o}>{o}</option>)}
    </select>
  )
}

/** Text style controls; `set` receives a partial style. */
function TextStyleFields({ st, set, text }: { st: TextStyle; set: (patch: Partial<TextStyle>) => void; text: string }) {
  return (
    <>
      <Field label="Font"><FontSelect value={st.font_id} onChange={(font_id) => set({ font_id })} needs={scriptsOf(text)} /></Field>
      <div className="grid grid-cols-2 gap-2">
        <Field label="Size"><NumberField value={st.font_size} min={6} max={400} onChange={(font_size) => set({ font_size })} suffix="px" /></Field>
        <Field label="Line height"><NumberField value={st.line_height || 1.2} min={0.8} max={3} step={0.1} onChange={(line_height) => set({ line_height })} /></Field>
      </div>
      <Field label="Color"><ColorField value={st.color} onChange={(color) => set({ color })} /></Field>
      <div className="grid grid-cols-2 gap-2">
        <Field label="Align">
          <Choice value={st.align || 'center'} onChange={(align) => set({ align })} options={[
            { value: 'left', label: <AlignLeft className="size-3.5" />, title: 'Left' },
            { value: 'center', label: <AlignCenter className="size-3.5" />, title: 'Center' },
            { value: 'right', label: <AlignRight className="size-3.5" />, title: 'Right' },
          ]} />
        </Field>
        <Field label="Vertical">
          <Choice value={st.valign || 'middle'} onChange={(valign) => set({ valign })} options={[
            { value: 'top', label: <AlignVerticalJustifyStart className="size-3.5" />, title: 'Top' },
            { value: 'middle', label: <AlignVerticalJustifyCenter className="size-3.5" />, title: 'Middle' },
            { value: 'bottom', label: <AlignVerticalJustifyEnd className="size-3.5" />, title: 'Bottom' },
          ]} />
        </Field>
      </div>
      <Toggle label="Background" on={!!st.background} onChange={(on) => set({ background: on ? { color: '#000000', opacity: 0.6, padding: 8 } : null })} />
      {st.background && (
        <div className="grid grid-cols-[1fr_4.5rem_4.5rem] gap-2">
          <ColorField value={st.background.color} onChange={(color) => set({ background: { ...st.background!, color } })} />
          <NumberField value={st.background.opacity} min={0} max={1} step={0.05} onChange={(opacity) => set({ background: { ...st.background!, opacity } })} />
          <NumberField value={st.background.padding} min={0} max={200} onChange={(padding) => set({ background: { ...st.background!, padding } })} suffix="px" />
        </div>
      )}
      <Toggle label="Outline" on={!!st.outline} onChange={(on) => set({ outline: on ? { color: '#000000', width: 2 } : null })} />
      {st.outline && (
        <div className="grid grid-cols-[1fr_4.5rem] gap-2">
          <ColorField value={st.outline.color} onChange={(color) => set({ outline: { ...st.outline!, color } })} />
          <NumberField value={st.outline.width} min={0} max={20} onChange={(width) => set({ outline: { ...st.outline!, width } })} suffix="px" />
        </div>
      )}
      <Toggle label="Shadow" on={!!st.shadow} onChange={(on) => set({ shadow: on ? { color: '#000000', x: 2, y: 2 } : null })} />
      {st.shadow && (
        <div className="grid grid-cols-[1fr_4rem_4rem] gap-2">
          <ColorField value={st.shadow.color} onChange={(color) => set({ shadow: { ...st.shadow!, color } })} />
          <NumberField value={st.shadow.x} min={-50} max={50} onChange={(x) => set({ shadow: { ...st.shadow!, x } })} suffix="x" />
          <NumberField value={st.shadow.y} min={-50} max={50} onChange={(y) => set({ shadow: { ...st.shadow!, y } })} suffix="y" />
        </div>
      )}
      <p className="text-2xs text-subtle-foreground">Letter spacing isn't available: FFmpeg's text renderer doesn't support it.</p>
    </>
  )
}

function Toggle({ label, on, onChange }: { label: string; on: boolean; onChange: (on: boolean) => void }) {
  return (
    <label className="flex items-center justify-between text-xs">
      {label}
      <Switch checked={on} onCheckedChange={onChange} />
    </label>
  )
}

function TimelineFields({ el }: { el: OverlayElement }) {
  const update = useStudio((s) => s.updateElement)
  const tl: Timeline = el.timeline ?? { in_ms: 0, out_ms: 0, loop_ms: 0, fade_in_ms: 0, fade_out_ms: 0 }
  const set = (patch: Partial<Timeline>) => {
    const next = { ...tl, ...patch }
    const empty = !next.in_ms && !next.out_ms && !next.loop_ms && !next.fade_in_ms && !next.fade_out_ms
    update(el.id, { timeline: empty ? null : next })
  }
  const sec = (ms: number) => ms / 1000
  return (
    <Section title="Timing">
      <div className="grid grid-cols-2 gap-2">
        <Field label="Appears at"><NumberField value={sec(tl.in_ms)} min={0} step={0.5} onChange={(v) => set({ in_ms: Math.round(v * 1000) })} suffix="s" /></Field>
        <Field label="Disappears at"><NumberField value={sec(tl.out_ms)} min={0} step={0.5} onChange={(v) => set({ out_ms: Math.round(v * 1000) })} suffix="s" /></Field>
        <Field label="Fade in"><NumberField value={sec(tl.fade_in_ms)} min={0} max={10} step={0.1} onChange={(v) => set({ fade_in_ms: Math.round(v * 1000) })} suffix="s" /></Field>
        <Field label="Fade out"><NumberField value={sec(tl.fade_out_ms)} min={0} max={10} step={0.1} onChange={(v) => set({ fade_out_ms: Math.round(v * 1000) })} suffix="s" /></Field>
        <Field label="Repeat every" className="col-span-2"><NumberField value={sec(tl.loop_ms)} min={0} step={1} onChange={(v) => set({ loop_ms: Math.round(v * 1000) })} suffix="s" /></Field>
      </div>
      <p className="text-2xs text-subtle-foreground">Times count from when the broadcast starts. Disappears at 0 means it stays on. Repeating needs an end time and can't fade.</p>
    </Section>
  )
}

export function PropertiesPanel() {
  const scene = useStudio((s) => s.scene)
  const selectedId = useStudio((s) => s.selectedId)
  const { updateElement, updateProps } = useStudio.getState()
  const el = scene?.elements.find((e) => e.id === selectedId)

  if (!scene) return null
  if (!el) {
    return (
      <div className="px-4 py-6 text-sm text-muted-foreground">
        <p className="font-medium text-foreground">Nothing selected</p>
        <p className="mt-1">Click an element on the canvas or in the layers list to edit it. Arrow keys nudge, Shift+arrows move 10 px, Ctrl+D duplicates, Delete removes.</p>
      </div>
    )
  }
  const p = el.props
  const setProps = (patch: Record<string, unknown>) => updateProps(el.id, patch)
  const geo = (patch: Partial<OverlayElement>) => updateElement(el.id, patch)
  const textOf = (k = 'text') => String(p[k] ?? '')

  return (
    <div className="pb-8">
      <Section title={ELEMENT_LABELS[el.type].label}>
        <Field label="Layer name"><TextField value={el.name} onChange={(name) => geo({ name })} /></Field>
        <div className="grid grid-cols-2 gap-2">
          <Field label="X"><NumberField value={el.x} onChange={(x) => geo({ x })} suffix="px" /></Field>
          <Field label="Y"><NumberField value={el.y} onChange={(y) => geo({ y })} suffix="px" /></Field>
          <Field label="Width"><NumberField value={el.width} min={2} max={4096} onChange={(width) => geo({ width })} suffix="px" /></Field>
          <Field label="Height"><NumberField value={el.height} min={2} max={4096} onChange={(height) => geo({ height })} suffix="px" /></Field>
          <Field label="Rotation"><NumberField value={el.rotation} min={-360} max={360} onChange={(rotation) => geo({ rotation })} suffix="°" /></Field>
          <Field label="Opacity"><NumberField value={el.opacity} min={0} max={1} step={0.05} onChange={(opacity) => geo({ opacity })} /></Field>
        </div>
      </Section>

      {(el.type === 'image' || el.type === 'logo' || el.type === 'watermark' || el.type === 'background') && (
        <Section title="Image">
          <AssetPicker value={el.asset_id} onChange={(asset_id) => geo({ asset_id })} />
          {el.type !== 'background' && (
            <Field label="Fit">
              <Choice value={p.fit || 'contain'} onChange={(fit) => setProps({ fit })} options={[
                { value: 'contain', label: 'Contain' }, { value: 'cover', label: 'Cover' }, { value: 'stretch', label: 'Stretch' },
              ]} />
            </Field>
          )}
          {el.type === 'background' && el.asset_id && <button type="button" className="text-xs text-muted-foreground underline" onClick={() => geo({ asset_id: null })}>Use a color instead</button>}
          {el.type === 'background' && !el.asset_id && (
            <div className="grid grid-cols-[1fr_5rem] gap-2">
              <Field label="Color"><ColorField value={p.color} onChange={(color) => setProps({ color })} /></Field>
              <Field label="Opacity"><NumberField value={p.opacity} min={0} max={1} step={0.05} onChange={(opacity) => setProps({ opacity })} /></Field>
            </div>
          )}
        </Section>
      )}

      {(el.type === 'text' || el.type === 'banner' || el.type === 'ticker' || el.type === 'scrolling_text') && (
        <Section title="Text">
          <TextField value={textOf()} multiline={el.type === 'text' || el.type === 'banner'} onChange={(text) => setProps({ text })} />
          {(el.type === 'ticker' || el.type === 'scrolling_text') && (
            <Field label="Speed"><NumberField value={p.speed} min={10} max={1000} onChange={(speed) => setProps({ speed })} suffix="px/s" /></Field>
          )}
        </Section>
      )}

      {el.type === 'banner' && (
        <Section title="Box">
          <div className="grid grid-cols-[1fr_4.5rem_4.5rem] gap-2">
            <ColorField value={p.bg_color} onChange={(bg_color) => setProps({ bg_color })} />
            <NumberField value={p.bg_opacity} min={0} max={1} step={0.05} onChange={(bg_opacity) => setProps({ bg_opacity })} />
            <NumberField value={p.radius} min={0} max={2000} onChange={(radius) => setProps({ radius })} suffix="r" />
          </div>
        </Section>
      )}
      {el.type === 'ticker' && (
        <Section title="Band">
          <div className="grid grid-cols-[1fr_5rem] gap-2">
            <ColorField value={p.band_color} onChange={(band_color) => setProps({ band_color })} />
            <NumberField value={p.band_opacity} min={0} max={1} step={0.05} onChange={(band_opacity) => setProps({ band_opacity })} />
          </div>
        </Section>
      )}

      {(el.type === 'clock' || el.type === 'date') && (
        <Section title={el.type === 'clock' ? 'Clock' : 'Date'}>
          <Field label="Format"><Select value={p.format} options={el.type === 'clock' ? CLOCK_FORMATS : DATE_FORMATS} onChange={(format) => setProps({ format })} /></Field>
          <Field label="Time zone"><Select value={p.timezone} options={TIMEZONES} onChange={(timezone) => setProps({ timezone })} /></Field>
          <p className="text-2xs text-subtle-foreground">Month and day names are in English. All clocks and dates in one overlay share a time zone.</p>
        </Section>
      )}

      {el.type === 'countdown' && (
        <Section title="Countdown">
          <Field label="Counts down to">
            <input type="datetime-local" className="h-8 rounded-md border border-input bg-surface-sunken/60 px-2 text-xs"
              value={toLocalInput(p.target)} onChange={(e) => e.target.value && setProps({ target: new Date(e.target.value).toISOString().replace(/\.\d+Z$/, 'Z') })} />
          </Field>
          <Field label="Format"><Choice value={p.format} onChange={(format) => setProps({ format })} options={[{ value: 'mm:ss', label: 'mm:ss' }, { value: 'hh:mm:ss', label: 'hh:mm:ss' }]} /></Field>
          <Field label="When it reaches zero, show"><TextField value={p.finished_text ?? ''} onChange={(finished_text) => setProps({ finished_text })} placeholder="Leave empty to stay at 00:00" /></Field>
          <p className="text-2xs text-subtle-foreground">The countdown is calculated when the broadcast starts.</p>
        </Section>
      )}

      {el.type === 'shape' && (
        <Section title="Shape">
          <Choice value={p.shape} onChange={(shape) => setProps({ shape })} options={[{ value: 'rect', label: 'Rectangle' }, { value: 'ellipse', label: 'Ellipse' }, { value: 'line', label: 'Line' }]} />
          <div className="grid grid-cols-[1fr_5rem] gap-2">
            <Field label="Fill"><ColorField value={p.fill || '#FFFFFF'} onChange={(fill) => setProps({ fill })} /></Field>
            <Field label="Opacity"><NumberField value={p.fill_opacity} min={0} max={1} step={0.05} onChange={(fill_opacity) => setProps({ fill_opacity })} /></Field>
          </div>
          <div className="grid grid-cols-[1fr_5rem] gap-2">
            <Field label="Stroke"><ColorField value={p.stroke || '#FFFFFF'} onChange={(stroke) => setProps({ stroke })} /></Field>
            <Field label="Width"><NumberField value={p.stroke_width} min={0} max={200} onChange={(stroke_width) => setProps({ stroke_width, stroke: p.stroke || '#FFFFFF' })} suffix="px" /></Field>
          </div>
          {p.shape === 'rect' && <Field label="Corner radius"><NumberField value={p.radius} min={0} max={2000} onChange={(radius) => setProps({ radius })} suffix="px" /></Field>}
        </Section>
      )}

      {el.type === 'frame' && (
        <Section title="Border">
          <Field label="Color"><ColorField value={p.color} onChange={(color) => setProps({ color })} /></Field>
          <div className="grid grid-cols-2 gap-2">
            <Field label="Width"><NumberField value={p.width} min={1} max={200} onChange={(width) => setProps({ width })} suffix="px" /></Field>
            <Field label="Corner radius"><NumberField value={p.radius} min={0} max={2000} onChange={(radius) => setProps({ radius })} suffix="px" /></Field>
          </div>
        </Section>
      )}

      {el.type === 'lower_third' && (
        <>
          <Section title="Lower third">
            <Field label="Title"><TextField value={textOf('title')} onChange={(title) => setProps({ title })} /></Field>
            <Field label="Subtitle"><TextField value={textOf('subtitle')} onChange={(subtitle) => setProps({ subtitle })} placeholder="Optional" /></Field>
            <div className="grid grid-cols-[1fr_5rem] gap-2">
              <Field label="Bar"><ColorField value={p.bar_color} onChange={(bar_color) => setProps({ bar_color })} /></Field>
              <Field label="Opacity"><NumberField value={p.bar_opacity} min={0} max={1} step={0.05} onChange={(bar_opacity) => setProps({ bar_opacity })} /></Field>
            </div>
            <div className="grid grid-cols-[1fr_5rem] gap-2">
              <Field label="Accent"><ColorField value={p.accent_color} onChange={(accent_color) => setProps({ accent_color })} /></Field>
              <Field label="Width"><NumberField value={p.accent_width} min={0} max={100} onChange={(accent_width) => setProps({ accent_width })} suffix="px" /></Field>
            </div>
            <Field label="Padding"><NumberField value={p.padding} min={0} max={200} onChange={(padding) => setProps({ padding })} suffix="px" /></Field>
          </Section>
          <Section title="Title style">
            <TextStyleFields st={p.title_style} text={textOf('title')} set={(patch) => setProps({ title_style: { ...p.title_style, ...patch } })} />
          </Section>
          {p.subtitle && (
            <Section title="Subtitle style">
              <TextStyleFields st={p.subtitle_style} text={textOf('subtitle')} set={(patch) => setProps({ subtitle_style: { ...p.subtitle_style, ...patch } })} />
            </Section>
          )}
        </>
      )}

      {['text', 'banner', 'ticker', 'scrolling_text', 'clock', 'date', 'countdown'].includes(el.type) && (
        <Section title="Text style">
          <TextStyleFields st={p as TextStyle} text={el.type === 'countdown' ? `0123 ${textOf('finished_text')}` : el.type === 'clock' || el.type === 'date' ? '0123 AM Monday' : textOf()}
            set={(patch) => setProps(patch)} />
        </Section>
      )}

      <TimelineFields el={el} />
    </div>
  )
}

function toLocalInput(iso: string): string {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return ''
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
}
