import type { LucideIcon } from 'lucide-react'
import type { ReactNode } from 'react'

export function EmptyState({ icon: Icon, title, description, children }: {
  icon: LucideIcon
  title: string
  description: string
  children?: ReactNode
}) {
  return (
    <div className="flex flex-col items-start gap-3 rounded-lg border border-dashed border-border-strong px-6 py-10 sm:px-10">
      <Icon className="size-5 text-subtle-foreground" aria-hidden />
      <div>
        <h2 className="text-lg font-medium">{title}</h2>
        <p className="mt-1 max-w-[60ch] text-muted-foreground">{description}</p>
      </div>
      {children}
    </div>
  )
}
