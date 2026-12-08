import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTopic } from '@/hooks/use-realtime'
import { api } from '@/lib/api'
import type { Source } from '@/types/api'
import type { SourceFormValues } from './schemas'

export const sourcesKey = ['sources'] as const

export function useSources() {
  const qc = useQueryClient()
  // Probe results arrive asynchronously over the socket.
  useTopic<Source>('sources', (e) => {
    if (e.type !== 'source.probed') return
    qc.setQueryData<Source[]>(sourcesKey, (list) => list?.map((s) => (s.id === e.data.id ? e.data : s)))
    qc.setQueryData(['sources', e.data.id], e.data)
  })
  return useQuery({ queryKey: sourcesKey, queryFn: () => api.get<Source[]>('sources') })
}

function toPayload(v: SourceFormValues) {
  return {
    name: v.name,
    type: v.type,
    url: v.type === 'file' ? '' : v.url,
    file_path: v.type === 'file' ? v.file_path : '',
    asset_ids: v.type === 'playlist' ? v.asset_ids : [],
    options: {
      timeout_seconds: v.timeout_seconds,
      reconnect: v.reconnect,
      loop: v.loop,
      ...(v.type === 'hls' ? { user_agent: v.user_agent, referer: v.referer } : {}),
    },
  }
}

export function useSaveSource(id?: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (v: SourceFormValues) =>
      id ? api.put<Source>(`sources/${id}`, toPayload(v)) : api.post<Source>('sources', toPayload(v)),
    onSuccess: () => qc.invalidateQueries({ queryKey: sourcesKey }),
  })
}

export function useDeleteSource() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api.delete(`sources/${id}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: sourcesKey }),
  })
}

export function useProbeSource() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api.post<Source>(`sources/${id}/probe`),
    onSuccess: (src) => qc.setQueryData<Source[]>(sourcesKey, (list) => list?.map((s) => (s.id === src.id ? src : s))),
  })
}

// ---- IPTV / M3U channel playlists

export interface M3UChannel {
  name: string
  url: string
  group?: string
  logo?: string
  tvg_id?: string
  user_agent?: string
  referer?: string
}

export interface ChannelImportResult {
  name: string
  source?: Source
  error?: string
}

/** Reads a playlist from a URL (fetched by the server) or its text. Saves nothing. */
export function useReadM3U() {
  return useMutation({
    mutationFn: (input: { url: string } | { content: string }) =>
      api.post<{ channels: M3UChannel[]; max_import: number }>('sources/m3u', input),
  })
}

export function useImportChannels() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (channels: M3UChannel[]) =>
      api.post<{ results: ChannelImportResult[] }>('sources/import', {
        channels: channels.map(({ name, url, user_agent, referer }) => ({ name, url, user_agent, referer })),
      }),
    onSuccess: () => qc.invalidateQueries({ queryKey: sourcesKey }),
  })
}
