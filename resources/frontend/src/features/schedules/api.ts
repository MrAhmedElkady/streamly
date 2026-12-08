import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '@/lib/api'

export interface Schedule {
  id: string
  broadcast_id: string
  kind: 'once' | 'recurring'
  timezone: string
  starts_at: string // local wall time in timezone
  rrule: string | null
  duration_seconds: number | null
  next_run_at: string | null
  last_triggered_at: string | null
  enabled: boolean
  describe: string
}

export interface Occurrence {
  schedule_id: string
  broadcast_id: string
  broadcast_name: string
  start: string
  end?: string
  recurring: boolean
  enabled: boolean
}

export interface ScheduleInput {
  broadcast_id: string
  kind: 'once' | 'recurring'
  timezone: string
  starts_at: string
  rrule: string
  duration_seconds: number | null
  enabled: boolean
}

export function useSchedules(broadcastId?: string) {
  return useQuery({
    queryKey: ['schedules', broadcastId ?? 'all'],
    queryFn: () => api.get<Schedule[]>(`schedules${broadcastId ? `?broadcast_id=${broadcastId}` : ''}`),
  })
}

export function useOccurrences(from: Date, to: Date) {
  return useQuery({
    queryKey: ['schedules', 'calendar', from.toISOString(), to.toISOString()],
    queryFn: () => api.get<Occurrence[]>(`schedules/calendar?from=${encodeURIComponent(from.toISOString())}&to=${encodeURIComponent(to.toISOString())}`),
  })
}

export function useSaveSchedule(id?: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: ScheduleInput) => (id ? api.put<Schedule>(`schedules/${id}`, body) : api.post<Schedule>('schedules', body)),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['schedules'] })
      qc.invalidateQueries({ queryKey: ['broadcasts'] })
    },
  })
}

export function useDeleteSchedule() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api.delete(`schedules/${id}`),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['schedules'] })
      qc.invalidateQueries({ queryKey: ['broadcasts'] })
    },
  })
}
