import { api, ApiError, setCsrfToken } from '@/lib/api'
import type { MediaAsset } from '@/types/api'

/**
 * Chunked, resumable upload: the server caps request bodies at 4 MB, so
 * files go up in pieces written straight to disk. A failed chunk is retried
 * from the offset the server reports.
 */
export async function uploadFile(
  file: File,
  folderId: string | null,
  onProgress: (fraction: number) => void,
  signal?: AbortSignal,
): Promise<MediaAsset> {
  const id = await uploadChunks(file, folderId, onProgress, signal)
  return api.post<MediaAsset>(`media-uploads/${id}/complete`)
}

/**
 * Sends the file in chunks and returns the upload id without finishing it,
 * for features that take the file over (IPTV playlists).
 */
export async function uploadChunks(
  file: File,
  folderId: string | null,
  onProgress: (fraction: number) => void,
  signal?: AbortSignal,
): Promise<string> {
  const begin = await api.post<{ upload_id: string; chunk_size: number }>('media-uploads', {
    filename: file.name, size: file.size, folder_id: folderId,
  })
  const id = begin.upload_id
  const chunk = begin.chunk_size
  let offset = 0
  let failures = 0
  while (offset < file.size) {
    if (signal?.aborted) throw new DOMException('Upload cancelled', 'AbortError')
    const blob = file.slice(offset, offset + chunk)
    try {
      offset = await putChunk(id, offset, blob, signal)
      failures = 0
      onProgress(offset / file.size)
    } catch (err) {
      if (signal?.aborted) throw err
      failures++
      if (failures > 4) throw err
      await new Promise((r) => setTimeout(r, 500 * 2 ** failures))
      const status = await api.get<{ offset: number }>(`media-uploads/${id}`)
      offset = status.offset
    }
  }
  return id
}

async function putChunk(id: string, offset: number, blob: Blob, signal?: AbortSignal): Promise<number> {
  const token = await csrf()
  const res = await fetch(`/api/v1/media-uploads/${id}?offset=${offset}`, {
    method: 'PUT',
    credentials: 'same-origin',
    headers: { 'Content-Type': 'application/octet-stream', 'X-CSRF-TOKEN': token },
    body: blob,
    signal,
  })
  setCsrfToken(res.headers.get('X-CSRF-TOKEN'))
  const body = await res.json().catch(() => null)
  if (!res.ok) throw new ApiError(res.status, body?.error ?? {})
  return body.data.offset as number
}

let cachedToken: string | null = null
async function csrf(): Promise<string> {
  if (cachedToken) return cachedToken
  const res = await fetch('/api/v1/auth/csrf', { credentials: 'same-origin' })
  cachedToken = res.headers.get('X-CSRF-TOKEN')
  return cachedToken ?? ''
}
