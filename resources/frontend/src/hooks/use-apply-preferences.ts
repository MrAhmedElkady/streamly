import { useEffect } from 'react'
import { applyPreferences, usePreferences } from '@/stores/preferences'

export function useApplyPreferences() {
  const theme = usePreferences((s) => s.theme)
  const accent = usePreferences((s) => s.accent)
  const density = usePreferences((s) => s.density)
  useEffect(() => applyPreferences({ theme, accent, density }), [theme, accent, density])
}
