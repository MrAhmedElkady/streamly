import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '@/lib/api'
import type { RecoveryPolicy } from '@/types/api'

export interface SettingsData {
  settings: {
    general: { instance_name: string; timezone: string }
    broadcast_defaults: { encoding_profile_id: string; output_strategy: 'auto' | 'tee' | 'fanout'; overlay_template_id: string; recovery: RecoveryPolicy }
    branding: { accent: string }
  }
  /** Present only for users with settings.manage. */
  environment?: Record<string, unknown>
}

export function useSettings() {
  return useQuery({ queryKey: ['settings'], queryFn: () => api.get<SettingsData>('settings') })
}

export function useSaveSetting(key: string) {
  const qc = useQueryClient()
  return useMutation({ mutationFn: (value: unknown) => api.put(`settings/${key}`, { value }), onSuccess: () => qc.invalidateQueries({ queryKey: ['settings'] }) })
}
