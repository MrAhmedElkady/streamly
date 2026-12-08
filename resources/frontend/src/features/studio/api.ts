import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '@/lib/api'
import type { OverlayTemplate, Scene } from './types'

export const templatesKey = ['overlay-templates'] as const

export function useTemplates() {
  return useQuery({ queryKey: templatesKey, queryFn: () => api.get<OverlayTemplate[]>('overlay-templates') })
}

export function useTemplate(id: string) {
  return useQuery({ queryKey: [...templatesKey, id], queryFn: () => api.get<OverlayTemplate>(`overlay-templates/${id}`), staleTime: Infinity })
}

export function useCreateTemplate() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: { name: string; scene: Scene }) => api.post<OverlayTemplate>('overlay-templates', body),
    onSuccess: () => qc.invalidateQueries({ queryKey: templatesKey }),
  })
}

export function useSaveTemplate(id: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: { name: string; description: string; scene: Scene }) => api.put<OverlayTemplate>(`overlay-templates/${id}`, body),
    onSuccess: (t) => {
      qc.invalidateQueries({ queryKey: templatesKey })
      qc.setQueryData([...templatesKey, id], t)
    },
  })
}

export function useTemplateActions() {
  const qc = useQueryClient()
  const done = () => qc.invalidateQueries({ queryKey: templatesKey })
  return {
    duplicate: useMutation({ mutationFn: (id: string) => api.post<OverlayTemplate>(`overlay-templates/${id}/duplicate`), onSuccess: done }),
    remove: useMutation({ mutationFn: (id: string) => api.delete(`overlay-templates/${id}`), onSuccess: done }),
  }
}

/** Renders the scene with FFmpeg on the server; returns an object URL for the PNG. */
export async function renderPreview(scene: Scene, sourceId: string | null, atMs: number): Promise<string> {
  const token = await fetch('/api/v1/auth/csrf', { credentials: 'same-origin' }).then((r) => r.headers.get('X-CSRF-TOKEN') ?? '')
  const res = await fetch('/api/v1/overlay-preview', {
    method: 'POST',
    credentials: 'same-origin',
    headers: { 'Content-Type': 'application/json', 'X-CSRF-TOKEN': token },
    body: JSON.stringify({ scene, source_id: sourceId ?? '', at_ms: Math.round(atMs) }),
  })
  if (!res.ok) {
    const body = await res.json().catch(() => null)
    const fields = body?.error?.fields as Record<string, string[]> | undefined
    throw new Error(fields?.scene?.[0] ?? body?.error?.message ?? 'Preview failed')
  }
  return URL.createObjectURL(await res.blob())
}
