import { ChevronDown, ChevronUp, Eye, EyeOff, Lock, Plus, Trash2, Unlock } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { useFonts } from '@/features/media/api'
import { cn } from '@/lib/utils'
import { ADD_ORDER, createElement, ELEMENT_LABELS } from './defaults'
import { byZ, useStudio, withOrder } from './store'
import type { ElementType } from './types'

export function LayersPanel() {
  const scene = useStudio((s) => s.scene)!
  const selectedId = useStudio((s) => s.selectedId)
  const { select, commit, updateElement } = useStudio.getState()
  const fonts = useFonts()
  const defaultFont = fonts.data?.find((f) => f.family === 'DejaVu Sans' && f.style === 'Book')?.id ?? fonts.data?.[0]?.id ?? ''
  const topFirst = byZ(scene.elements).reverse()

  const add = (type: ElementType) => {
    const z = scene.elements.length ? Math.max(...scene.elements.map((e) => e.z)) + 1 : 0
    const el = createElement(type, scene.canvas, defaultFont, z)
    commit((s) => ({ ...s, elements: [...s.elements, el] }))
    select(el.id)
  }

  const move = (id: string, dir: 1 | -1) => {
    const ordered = byZ(scene.elements)
    const i = ordered.findIndex((e) => e.id === id)
    const j = i + dir
    if (j < 0 || j >= ordered.length) return
    ;[ordered[i], ordered[j]] = [ordered[j], ordered[i]]
    commit((s) => ({ ...s, elements: withOrder(ordered) }))
  }

  return (
    <div className="flex h-full min-h-0 flex-col">
      <div className="flex items-center justify-between border-b border-border px-3 py-2">
        <h2 className="text-xs font-medium">Layers</h2>
        <DropdownMenu>
          <DropdownMenuTrigger asChild><Button size="sm" variant="secondary"><Plus /> Add</Button></DropdownMenuTrigger>
          <DropdownMenuContent align="end" className="w-64">
            {ADD_ORDER.map((t) => {
              const meta = ELEMENT_LABELS[t]
              return (
                <DropdownMenuItem key={t} onSelect={() => add(t)} className="items-start">
                  <meta.icon className="mt-0.5" />
                  <span>
                    <span className="block">{meta.label}</span>
                    <span className="block text-2xs text-muted-foreground">{meta.hint}</span>
                  </span>
                </DropdownMenuItem>
              )
            })}
          </DropdownMenuContent>
        </DropdownMenu>
      </div>
      <ul className="min-h-0 flex-1 overflow-y-auto py-1" aria-label="Layers, top first">
        {topFirst.length === 0 && <li className="px-3 py-6 text-xs text-muted-foreground">Add a logo, a lower third or text to start.</li>}
        {topFirst.map((el, idx) => {
          const meta = ELEMENT_LABELS[el.type]
          return (
            <li key={el.id}
              className={cn('group flex h-9 items-center gap-1.5 pr-1 pl-3 text-[0.8125rem] hover:bg-accent/60', selectedId === el.id && 'bg-accent')}
              onClick={() => select(el.id)}>
              <meta.icon className={cn('size-3.5 shrink-0 text-muted-foreground', selectedId === el.id && 'text-brand')} />
              <span className={cn('flex-1 truncate', !el.visible && 'text-subtle-foreground line-through')}>{el.name || meta.label}</span>
              <span className="flex items-center opacity-60 group-hover:opacity-100">
                <IconButton label="Move up" disabled={idx === 0} onClick={() => move(el.id, 1)}><ChevronUp /></IconButton>
                <IconButton label="Move down" disabled={idx === topFirst.length - 1} onClick={() => move(el.id, -1)}><ChevronDown /></IconButton>
                <IconButton label={el.visible ? 'Hide' : 'Show'} onClick={() => updateElement(el.id, { visible: !el.visible })}>{el.visible ? <Eye /> : <EyeOff />}</IconButton>
                <IconButton label={el.locked ? 'Unlock' : 'Lock'} onClick={() => updateElement(el.id, { locked: !el.locked })}>{el.locked ? <Lock /> : <Unlock />}</IconButton>
                <IconButton label="Delete" onClick={() => { commit((s) => ({ ...s, elements: s.elements.filter((x) => x.id !== el.id) })); if (selectedId === el.id) select(null) }}><Trash2 /></IconButton>
              </span>
            </li>
          )
        })}
      </ul>
    </div>
  )
}

function IconButton({ label, onClick, disabled, children }: { label: string; onClick: () => void; disabled?: boolean; children: React.ReactNode }) {
  return (
    <button type="button" aria-label={label} title={label} disabled={disabled}
      onClick={(e) => { e.stopPropagation(); onClick() }}
      className="grid size-6 place-items-center rounded text-muted-foreground hover:bg-accent hover:text-foreground disabled:opacity-30 [&_svg]:size-3.5">
      {children}
    </button>
  )
}
