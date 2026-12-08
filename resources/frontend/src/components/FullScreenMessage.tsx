import { Loader2 } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Wordmark } from './Wordmark'

interface Props {
  title: string
  description?: string
  busy?: boolean
  action?: { label: string; onClick: () => void }
}

export function FullScreenMessage({ title, description, busy, action }: Props) {
  return (
    <div className="grid min-h-dvh place-items-center bg-background p-6">
      <div className="flex max-w-sm flex-col items-center gap-4 text-center">
        <Wordmark />
        <div className="flex items-center gap-2 text-sm text-muted-foreground">
          {busy && <Loader2 className="size-4 animate-spin" aria-hidden />}
          <span>{title}</span>
        </div>
        {description && <p className="text-sm text-subtle-foreground">{description}</p>}
        {action && (
          <Button variant="outline" size="sm" onClick={action.onClick}>
            {action.label}
          </Button>
        )}
      </div>
    </div>
  )
}
