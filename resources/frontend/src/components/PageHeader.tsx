import type { ReactNode } from 'react'

export function PageHeader({ title, description, actions }: { title: string; description?: string; actions?: ReactNode }) {
  return (
    <div className="flex flex-wrap items-end justify-between gap-x-4 gap-y-3 border-b border-border px-[var(--gutter)] pt-4 pb-4 sm:pt-6 sm:pb-5">
      <div className="min-w-0">
        <h1 className="text-xl font-semibold sm:text-2xl">{title}</h1>
        {description && <p className="mt-1 line-clamp-2 max-w-[65ch] text-[0.8125rem] text-muted-foreground sm:line-clamp-none sm:text-sm">{description}</p>}
      </div>
      {actions && <div className="flex flex-wrap items-center gap-2">{actions}</div>}
    </div>
  )
}

export function Page({ children }: { children: ReactNode }) {
  return <div className="px-[var(--gutter)] py-4 sm:py-6">{children}</div>
}
