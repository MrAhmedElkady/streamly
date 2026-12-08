import { Check, ChevronsUpDown } from 'lucide-react'
import { useEffect, useMemo, useState, type ReactNode } from 'react'
import { Button } from '@/components/ui/button'
import { Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList } from '@/components/ui/command'
import { Input } from '@/components/ui/input'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { fontFamilyFor, useFonts, useImages } from '@/features/media/api'
import { cn } from '@/lib/utils'

export function Field({ label, children, className }: { label: string; children: ReactNode; className?: string }) {
  return (
    <label className={cn('flex flex-col gap-1', className)}>
      <span className="text-2xs text-muted-foreground">{label}</span>
      {children}
    </label>
  )
}

export function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="space-y-3 border-b border-border px-4 py-4 last:border-b-0">
      <h3 className="text-xs font-medium">{title}</h3>
      {children}
    </section>
  )
}

/** Number input that commits on blur/Enter, so typing doesn't flood history. */
export function NumberField({ value, onChange, min, max, step = 1, suffix }: { value: number; onChange: (v: number) => void; min?: number; max?: number; step?: number; suffix?: string }) {
  const [draft, setDraft] = useState(String(value))
  useEffect(() => setDraft(String(Math.round(value * 1000) / 1000)), [value])
  const commit = () => {
    let v = Number(draft)
    if (!Number.isFinite(v)) { setDraft(String(value)); return }
    if (min !== undefined) v = Math.max(min, v)
    if (max !== undefined) v = Math.min(max, v)
    if (v !== value) onChange(v)
    else setDraft(String(value))
  }
  return (
    <div className="relative">
      <Input type="number" value={draft} step={step} min={min} max={max} className="tabular h-8 pr-7 text-xs"
        onChange={(e) => setDraft(e.target.value)} onBlur={commit} onKeyDown={(e) => e.key === 'Enter' && commit()} />
      {suffix && <span className="pointer-events-none absolute top-1/2 right-2 -translate-y-1/2 text-2xs text-muted-foreground">{suffix}</span>}
    </div>
  )
}

export function TextField({ value, onChange, multiline, placeholder }: { value: string; onChange: (v: string) => void; multiline?: boolean; placeholder?: string }) {
  const [draft, setDraft] = useState(value)
  useEffect(() => setDraft(value), [value])
  const commit = () => { if (draft !== value) onChange(draft) }
  return multiline ? (
    <textarea dir="auto" value={draft} rows={3} placeholder={placeholder} onChange={(e) => setDraft(e.target.value)} onBlur={commit}
      className="w-full resize-y rounded-md border border-input bg-surface-sunken/60 px-2.5 py-1.5 text-sm outline-none focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50" />
  ) : (
    <Input dir="auto" value={draft} placeholder={placeholder} className="h-8 text-sm" onChange={(e) => setDraft(e.target.value)} onBlur={commit} onKeyDown={(e) => e.key === 'Enter' && commit()} />
  )
}

export function ColorField({ value, onChange }: { value: string; onChange: (v: string) => void }) {
  const [draft, setDraft] = useState(value)
  useEffect(() => setDraft(value), [value])
  return (
    <div className="flex items-center gap-1.5">
      <input type="color" value={/^#[0-9a-fA-F]{6}$/.test(value) ? value : '#000000'} onChange={(e) => onChange(e.target.value.toUpperCase())}
        className="h-8 w-9 shrink-0 cursor-pointer rounded-md border border-input bg-transparent p-0.5" aria-label="Pick color" />
      <Input value={draft} className="tabular h-8 font-mono text-xs uppercase" maxLength={7}
        onChange={(e) => setDraft(e.target.value)}
        onBlur={() => (/^#[0-9a-fA-F]{6}$/.test(draft) ? onChange(draft.toUpperCase()) : setDraft(value))} />
    </div>
  )
}

export function Choice<T extends string>({ value, options, onChange }: { value: T; options: { value: T; label: ReactNode; title?: string }[]; onChange: (v: T) => void }) {
  return (
    <div className="flex rounded-md border border-input p-0.5">
      {options.map((o) => (
        <button key={o.value} type="button" title={o.title} aria-pressed={value === o.value} onClick={() => onChange(o.value)}
          className={cn('flex h-7 flex-1 items-center justify-center rounded-[4px] text-xs text-muted-foreground', value === o.value && 'bg-accent text-foreground')}>
          {o.label}
        </button>
      ))}
    </div>
  )
}

/** Searchable font list with script coverage, previewed in its own face. */
export function FontSelect({ value, onChange, needs }: { value: string; onChange: (id: string) => void; needs: ('latin' | 'arabic')[] }) {
  const { data: fonts } = useFonts()
  const [open, setOpen] = useState(false)
  const current = fonts?.find((f) => f.id === value)
  const missing = current ? needs.filter((s) => !current.scripts.includes(s)) : []
  const sorted = useMemo(() => {
    const list = fonts ?? []
    // fonts that cover everything the text needs first
    return [...list].sort((a, b) => Number(needs.every((s) => b.scripts.includes(s))) - Number(needs.every((s) => a.scripts.includes(s))))
  }, [fonts, needs])
  return (
    <div className="space-y-1">
      <Popover open={open} onOpenChange={setOpen}>
        <PopoverTrigger asChild>
          <Button variant="outline" size="sm" className="w-full justify-between font-normal">
            <span className="truncate" style={{ fontFamily: value ? `"${fontFamilyFor(value)}"` : undefined }}>
              {current ? `${current.family} ${current.style}` : 'Choose a font'}
            </span>
            <ChevronsUpDown className="opacity-50" />
          </Button>
        </PopoverTrigger>
        <PopoverContent className="w-72 p-0" align="start">
          <Command>
            <CommandInput placeholder="Search fonts" />
            <CommandList>
              <CommandEmpty>No font found.</CommandEmpty>
              <CommandGroup>
                {sorted.slice(0, 400).map((f) => (
                  <CommandItem key={f.id} value={`${f.family} ${f.style} ${f.id}`} onSelect={() => { onChange(f.id); setOpen(false) }}>
                    <Check className={cn('size-3.5', value === f.id ? 'opacity-100' : 'opacity-0')} />
                    <span className="flex-1 truncate">{f.family} <span className="text-muted-foreground">{f.style}</span></span>
                    <span className="text-2xs text-muted-foreground">{f.scripts.map((s) => (s === 'arabic' ? 'ع' : 'Aa')).join(' ')}</span>
                  </CommandItem>
                ))}
              </CommandGroup>
            </CommandList>
          </Command>
        </PopoverContent>
      </Popover>
      {missing.length > 0 && (
        <p className="text-2xs text-status-warn">This font has no {missing.join(' or ')} letters. FFmpeg can't fall back to another font, so pick one that covers your text.</p>
      )}
    </div>
  )
}

export function AssetPicker({ value, onChange }: { value: string | null | undefined; onChange: (id: string) => void }) {
  const { data } = useImages()
  const images = (data ?? []).filter((a) => a.status === 'ready')
  if (!images.length) return <p className="text-xs text-muted-foreground">Upload images in Media first.</p>
  return (
    <div className="grid max-h-56 grid-cols-3 gap-1.5 overflow-y-auto pr-1">
      {images.map((a) => (
        <button key={a.id} type="button" title={a.name} onClick={() => onChange(a.id)}
          className={cn('aspect-square overflow-hidden rounded-md border bg-[repeating-conic-gradient(#2a2e33_0%_25%,#24272b_0%_50%)] bg-[length:12px_12px] p-1',
            value === a.id ? 'border-brand ring-2 ring-brand/40' : 'border-border hover:border-border-strong')}>
          <img src={a.thumbnail_url} alt={a.name} className="h-full w-full object-contain" />
        </button>
      ))}
    </div>
  )
}

/** Scripts a text needs, for font warnings (same ranges as the server check). */
export function scriptsOf(text: string): ('latin' | 'arabic')[] {
  const out: ('latin' | 'arabic')[] = []
  if (/[A-Za-z]/.test(text)) out.push('latin')
  if (/[؀-ۿݐ-ݿﭐ-﷿ﹰ-﻿]/.test(text)) out.push('arabic')
  return out
}
