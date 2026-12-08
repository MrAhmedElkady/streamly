import type { LucideIcon } from 'lucide-react'
import { EmptyState } from '@/components/EmptyState'
import { Page, PageHeader } from '@/components/PageHeader'

/**
 * Sections whose backend is not built yet. They say so plainly instead of
 * showing sample data.
 */
export function SectionPlaceholder({ title, description, icon, plannedFor, detail }: {
  title: string
  description: string
  icon: LucideIcon
  plannedFor: string
  detail: string
}) {
  return (
    <>
      <PageHeader title={title} description={description} />
      <Page>
        <EmptyState icon={icon} title={`${title} isn't available yet`} description={detail}>
          <p className="text-xs text-subtle-foreground">Planned for {plannedFor}.</p>
        </EmptyState>
      </Page>
    </>
  )
}
