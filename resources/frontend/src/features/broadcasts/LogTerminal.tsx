import { ArrowDownToLine, Copy, Download, Pause, Play, Search } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'
import { cn } from '@/lib/utils'
import type { LogLine } from '@/types/api'
import { useBroadcastLogs } from './api'
import { copyText } from '@/lib/browser'

type LevelFilter = 'all' | 'warning' | 'error'
const RENDER_LIMIT = 1500

const LEVEL_STYLE: Record<LogLine['level'], string> = {
  error: 'text-status-fail',
  warning: 'text-status-warn',
  info: 'text-[#c9ced4]',
  debug: 'text-[#7d858e]',
}

export function LogTerminal({ broadcastId }: { broadcastId: string }) {
  const [paused, setPaused] = useState(false)
  const [level, setLevel] = useState<LevelFilter>('all')
  const [query, setQuery] = useState('')
  const [follow, setFollow] = useState(true)
  const { data, isPending } = useBroadcastLogs(broadcastId, paused)
  const scroller = useRef<HTMLDivElement>(null)

  const lines = useMemo(() => {
    const q = query.trim().toLowerCase()
    const all = data?.lines ?? []
    const filtered = all.filter((l) =>
      (level === 'all' || (level === 'error' ? l.level === 'error' : l.level === 'error' || l.level === 'warning')) &&
      (!q || l.message.toLowerCase().includes(q)))
    return filtered.slice(-RENDER_LIMIT)
  }, [data, level, query])

  useEffect(() => {
    if (follow && scroller.current) scroller.current.scrollTop = scroller.current.scrollHeight
  }, [lines, follow])

  const onScroll = () => {
    const el = scroller.current
    if (!el) return
    setFollow(el.scrollHeight - el.scrollTop - el.clientHeight < 24)
  }

  const copy = async () => {
    try {
      await copyText(lines.map((l) => `[${l.level}] ${l.message}`).join('\n'))
    } catch (e) {
      toast.error((e as Error).message)
      return
    }
    toast.success(`Copied ${lines.length} lines`)
  }

  return (
    <section aria-labelledby="logs-title" className="flex min-h-0 flex-col overflow-hidden rounded-lg border border-border bg-surface">
      <div className="flex flex-wrap items-center gap-2 border-b border-border px-3 py-2">
        <h2 id="logs-title" className="mr-auto text-base font-medium">FFmpeg log</h2>
        <ToggleGroup type="single" size="sm" variant="outline" value={level} onValueChange={(v) => v && setLevel(v as LevelFilter)}>
          <ToggleGroupItem value="all" className="px-2.5 text-xs">All</ToggleGroupItem>
          <ToggleGroupItem value="warning" className="px-2.5 text-xs">Warnings</ToggleGroupItem>
          <ToggleGroupItem value="error" className="px-2.5 text-xs">Errors</ToggleGroupItem>
        </ToggleGroup>
        <div className="relative">
          <Search className="pointer-events-none absolute top-1/2 left-2 size-3.5 -translate-y-1/2 text-muted-foreground" />
          <Input value={query} onChange={(e) => setQuery(e.target.value)} placeholder="Search" aria-label="Search log" className="h-8 w-40 pl-7 text-xs" />
        </div>
        <Button variant="ghost" size="icon-sm" onClick={() => setPaused((p) => !p)} aria-label={paused ? 'Resume live log' : 'Pause live log'} title={paused ? 'Resume' : 'Pause'}>
          {paused ? <Play /> : <Pause />}
        </Button>
        <Button variant="ghost" size="icon-sm" onClick={copy} aria-label="Copy visible lines" title="Copy"><Copy /></Button>
        {data?.runId && (
          <Button variant="ghost" size="icon-sm" asChild title="Download full log">
            <a href={`/api/v1/broadcasts/${broadcastId}/logs/download?run=${data.runId}`} aria-label="Download full log"><Download /></a>
          </Button>
        )}
      </div>
      <div className="relative min-h-0 flex-1">
        <div
          ref={scroller}
          onScroll={onScroll}
          role="log"
          aria-live="off"
          className="h-full min-h-72 overflow-y-auto bg-[#101214] px-3 py-2 font-mono text-[0.75rem] leading-5"
        >
          {isPending && <p className="text-[#7d858e]">Loading log…</p>}
          {!isPending && lines.length === 0 && (
            <p className="text-[#7d858e]">{data?.lines.length ? 'No lines match the filter.' : 'No log yet. Lines appear here as soon as the broadcast starts.'}</p>
          )}
          {lines.map((l, i) => (
            <div key={i} className={cn('break-all whitespace-pre-wrap', LEVEL_STYLE[l.level])}>
              {l.level !== 'info' && <span className="mr-2 opacity-70">{l.level === 'error' ? 'ERR' : l.level === 'warning' ? 'WRN' : 'DBG'}</span>}
              {l.message}
            </div>
          ))}
        </div>
        {!follow && lines.length > 0 && (
          <Button size="sm" variant="secondary" className="absolute right-4 bottom-3 shadow-overlay" onClick={() => setFollow(true)}>
            <ArrowDownToLine /> Latest
          </Button>
        )}
        {paused && <span className="absolute top-2 right-4 rounded bg-status-warn/20 px-2 py-0.5 text-xs text-status-warn">Paused</span>}
      </div>
      {data?.source === 'stored' && (
        <p className="border-t border-border px-3 py-1.5 text-xs text-muted-foreground">This run isn't on this server anymore, so only its warnings and errors are shown. Download the full log for everything.</p>
      )}
    </section>
  )
}
