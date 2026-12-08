import { Toaster as Sonner, type ToasterProps } from 'sonner'
import { resolveTheme, usePreferences } from '@/stores/preferences'

export function Toaster(props: ToasterProps) {
  const theme = usePreferences((s) => s.theme)
  return (
    <Sonner
      theme={resolveTheme(theme)}
      position="bottom-right"
      toastOptions={{
        classNames: {
          toast: 'bg-popover! text-popover-foreground! border-border! shadow-overlay! rounded-lg! font-sans!',
          description: 'text-muted-foreground!',
        },
      }}
      {...props}
    />
  )
}
