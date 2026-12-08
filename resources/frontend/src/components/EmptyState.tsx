import type { LucideIcon } from 'lucide-react'
import type { ReactNode } from 'react'

// Centered empty state (shadcn "Empty" pattern): icon tile, title, one line
// of guidance, then the primary action.
export function EmptyState({ icon: Icon, title, description, children }: {
  icon: LucideIcon
  title: string
  description: string
  children?: ReactNode
}) {
  return (
    <div className="flex flex-col items-center justify-center gap-4 rounded-xl border border-dashed border-border-strong px-6 py-14 text-center sm:py-20">
      <div className="flex size-11 items-center justify-center rounded-lg border border-border bg-muted text-muted-foreground shadow-xs">
        <Icon className="size-5" aria-hidden />
      </div>
      <div className="space-y-1.5">
        <h2 className="text-base font-semibold tracking-tight">{title}</h2>
        <p className="mx-auto max-w-[52ch] text-sm text-muted-foreground">{description}</p>
      </div>
      {children && <div className="flex flex-wrap items-center justify-center gap-2">{children}</div>}
    </div>
  )
}
