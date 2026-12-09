import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { sourcesKey, type ChannelImportResult } from '@/features/sources/api'
import { useTopic } from '@/hooks/use-realtime'
import { api } from '@/lib/api'

export type PlaylistStatus = 'pending' | 'downloading' | 'ready' | 'failed'
export type ChannelKind = 'live' | 'movie' | 'series'

export interface IPTVPlaylist {
  id: string
  name: string
  origin: 'url' | 'upload' | 'paste'
  url: string
  user_agent: string
  status: PlaylistStatus
  error: string | null
  bytes: number
  total_bytes: number
  channel_count: number
  group_count: number
  refreshed_at: string | null
  created_at: string
  updated_at: string
  groups?: { name: string; count: number }[]
  kinds?: Record<ChannelKind, number>
}

export interface PlaylistChannel {
  index: number
  name: string
  group: string
  logo: string
  tvg_id: string
  kind: ChannelKind
  display_url: string
}

export interface ChannelPage {
  data: PlaylistChannel[]
  meta: { total: number; page: number; per_page: number; pages: number }
}

export const playlistsKey = ['iptv-playlists'] as const

/** Saved playlists, kept current while they download. */
export function usePlaylists() {
  const qc = useQueryClient()
  useTopic<IPTVPlaylist>('sources', (e) => {
    if (e.type !== 'playlist.updated') return
    const p = e.data
    qc.setQueryData<IPTVPlaylist[]>(playlistsKey, (list) => list?.map((x) => (x.id === p.id ? { ...x, ...p } : x)))
    if (p.status === 'ready' || p.status === 'failed') {
      qc.invalidateQueries({ queryKey: [...playlistsKey, p.id] })
    }
  })
  return useQuery({ queryKey: playlistsKey, queryFn: () => api.get<IPTVPlaylist[]>('iptv-playlists') })
}

export function usePlaylist(id: string | null, kind: ChannelKind | '') {
  return useQuery({
    queryKey: [...playlistsKey, id, kind],
    queryFn: () => api.get<IPTVPlaylist>(`iptv-playlists/${id}${kind ? `?kind=${kind}` : ''}`),
    enabled: !!id,
    placeholderData: keepPreviousData,
  })
}

export function useChannels(id: string | null, q: { group: string; kind: string; search: string; page: number; perPage: number }, enabled: boolean) {
  const params = new URLSearchParams({ page: String(q.page), per_page: String(q.perPage) })
  if (q.group) params.set('group', q.group)
  if (q.kind) params.set('kind', q.kind)
  if (q.search) params.set('search', q.search)
  return useQuery({
    queryKey: [...playlistsKey, id, 'channels', params.toString()],
    queryFn: async (): Promise<ChannelPage> => {
      const res = await fetch(`/api/v1/iptv-playlists/${id}/channels?${params}`, { credentials: 'same-origin' })
      const body = await res.json()
      if (!res.ok) throw new Error(body?.error?.message ?? 'Could not load channels')
      return body
    },
    enabled: !!id && enabled,
    placeholderData: keepPreviousData,
  })
}

export function useAddPlaylist() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: { name?: string; url?: string; user_agent?: string; upload_id?: string; content?: string }) =>
      api.post<IPTVPlaylist>('iptv-playlists', body),
    onSuccess: () => qc.invalidateQueries({ queryKey: playlistsKey }),
  })
}

export function usePlaylistActions() {
  const qc = useQueryClient()
  const done = () => qc.invalidateQueries({ queryKey: playlistsKey })
  return {
    refresh: useMutation({ mutationFn: (id: string) => api.post<IPTVPlaylist>(`iptv-playlists/${id}/refresh`), onSuccess: done }),
    remove: useMutation({ mutationFn: (id: string) => api.delete(`iptv-playlists/${id}`), onSuccess: done }),
    importChannels: useMutation({
      mutationFn: ({ id, ...body }: { id: string; indexes?: number[]; group?: string }) =>
        api.post<{ results: ChannelImportResult[] }>(`iptv-playlists/${id}/import`, body),
      onSuccess: () => qc.invalidateQueries({ queryKey: sourcesKey }),
    }),
  }
}
