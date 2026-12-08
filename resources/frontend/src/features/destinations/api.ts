import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '@/lib/api'
import type { Destination, DestinationHistory, DestinationPlatform, EncodingProfile } from '@/types/api'

export const destinationsKey = ['destinations'] as const

export const PLATFORMS: { value: DestinationPlatform; label: string; keyHelp: string }[] = [
  { value: 'telegram', label: 'Telegram', keyHelp: 'In Telegram: start a live stream in your channel, choose "Stream with…", and copy the server URL and stream key.' },
  { value: 'youtube', label: 'YouTube', keyHelp: 'YouTube Studio → Go live → Stream. Copy the stream key.' },
  { value: 'facebook', label: 'Facebook', keyHelp: 'Live Producer → Streaming software. Copy the stream key.' },
  { value: 'twitch', label: 'Twitch', keyHelp: 'Creator Dashboard → Settings → Stream. Copy the primary stream key.' },
  { value: 'kick', label: 'Kick', keyHelp: 'Dashboard → Settings → Stream URL & Key.' },
  { value: 'custom_rtmp', label: 'Custom RTMP', keyHelp: 'The stream name or key your RTMP server expects, if any.' },
]

export const platformLabel = (p: DestinationPlatform) => PLATFORMS.find((x) => x.value === p)?.label ?? p

export function useDestinations() {
  return useQuery({ queryKey: destinationsKey, queryFn: () => api.get<Destination[]>('destinations') })
}

export function usePlatformPresets() {
  return useQuery({
    queryKey: ['destination-platforms'],
    queryFn: () => api.get<Record<DestinationPlatform, string>>('destination-platforms'),
    staleTime: Infinity,
  })
}

export function useEncodingProfiles() {
  return useQuery({ queryKey: ['encoding-profiles'], queryFn: () => api.get<EncodingProfile[]>('encoding-profiles'), staleTime: 300_000 })
}

export interface DestinationPayload {
  name: string
  platform: DestinationPlatform
  rtmp_url: string
  stream_key?: string | null
  enabled?: boolean
}

export function useSaveDestination(id?: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (p: DestinationPayload) =>
      id ? api.put<Destination>(`destinations/${id}`, p) : api.post<Destination>('destinations', p),
    onSuccess: () => qc.invalidateQueries({ queryKey: destinationsKey }),
  })
}

export function useDeleteDestination() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api.delete(`destinations/${id}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: destinationsKey }),
  })
}

export function useTestDestination() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api.post<{ ok: boolean; message: string; duration_ms: number }>(`destinations/${id}/test`),
    onSettled: () => qc.invalidateQueries({ queryKey: destinationsKey }),
  })
}

export function useDestinationHistory(id: string | undefined) {
  return useQuery({
    queryKey: ['destinations', id, 'history'],
    queryFn: () => api.get<DestinationHistory[]>(`destinations/${id}/history`),
    enabled: !!id,
  })
}
