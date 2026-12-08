import { cn } from '@/lib/utils'

/**
 * Streamly mark: a tally lamp (the light on a broadcast camera that says
 * "you're on") beside the name set in Archivo's condensed width.
 */
export function Wordmark({ compact, className }: { compact?: boolean; className?: string }) {
  return (
    <span className={cn('inline-flex items-center gap-2 select-none', className)}>
      <span aria-hidden className="relative grid size-5 place-items-center rounded-[5px] bg-brand">
        <span className="size-1.5 rounded-full bg-primary-foreground" />
      </span>
      {!compact && (
        <span className="display text-[1.05rem] font-semibold tracking-tight" style={{ fontVariationSettings: '"wdth" 75' }}>
          Streamly
        </span>
      )}
    </span>
  )
}
