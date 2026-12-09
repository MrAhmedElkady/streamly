import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useTopic } from '@/hooks/use-realtime'
import { api } from '@/lib/api'
import type { FontInfo, MediaAsset, MediaFolder } from '@/types/api'

export const mediaKey = ['media'] as const

export interface MediaFilter {
  folder: string // 'all' | 'root' | folder id
  kind: string
  search: string
}

export function useMedia(filter: MediaFilter) {
  const qc = useQueryClient()
  useTopic<MediaAsset>('media', (e) => {
    if (e.type === 'media.ready') qc.invalidateQueries({ queryKey: mediaKey })
  })
  const params = new URLSearchParams()
  if (filter.folder !== 'all') params.set('folder_id', filter.folder)
  if (filter.kind) params.set('kind', filter.kind)
  if (filter.search) params.set('search', filter.search)
  return useQuery({ queryKey: [...mediaKey, filter], queryFn: () => api.get<MediaAsset[]>(`media?${params}`) })
}

export function useImages() {
  const qc = useQueryClient()
  useTopic<MediaAsset>('media', (e) => {
    if (e.type === 'media.ready') qc.invalidateQueries({ queryKey: mediaKey })
  })
  return useQuery({ queryKey: [...mediaKey, 'images'], queryFn: () => api.get<MediaAsset[]>('media?kind=image') })
}

export function useFolders() {
  return useQuery({ queryKey: ['media-folders'], queryFn: () => api.get<MediaFolder[]>('media-folders') })
}

export function useFonts() {
  return useQuery({ queryKey: ['fonts'], queryFn: () => api.get<FontInfo[]>('fonts'), staleTime: 300_000 })
}

export function useUpdateAsset() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, ...body }: { id: string; name?: string; folder_id?: string }) => api.put<MediaAsset>(`media/${id}`, body),
    onSuccess: () => qc.invalidateQueries({ queryKey: mediaKey }),
  })
}

export function useDeleteAsset() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api.delete(`media/${id}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: mediaKey }),
  })
}

export function useFolderMutations() {
  const qc = useQueryClient()
  const done = () => qc.invalidateQueries({ queryKey: ['media-folders'] })
  return {
    create: useMutation({ mutationFn: (name: string) => api.post<MediaFolder>('media-folders', { name }), onSuccess: done }),
    rename: useMutation({ mutationFn: ({ id, name }: { id: string; name: string }) => api.put(`media-folders/${id}`, { name }), onSuccess: done }),
    remove: useMutation({ mutationFn: (id: string) => api.delete(`media-folders/${id}`), onSuccess: done }),
  }
}

/** Loads a font file once so the browser can render with it. */
const loaded = new Set<string>()
export function fontFamilyFor(id: string): string {
  const family = `sf-${id}`
  if (!loaded.has(id) && typeof FontFace !== 'undefined') {
    loaded.add(id)
    const face = new FontFace(family, `url(/api/v1/fonts/${id}/file)`)
    face.load().then((f) => document.fonts.add(f)).catch(() => loaded.delete(id))
  }
  return family
}
