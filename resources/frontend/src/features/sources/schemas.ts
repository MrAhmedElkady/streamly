import { z } from 'zod'

// Mirrors SourceService.normalize.
export const sourceSchema = z
  .object({
    name: z.string().trim().min(1, 'Enter a name.').max(120),
    type: z.enum(['hls', 'rtmp', 'srt', 'file', 'playlist']),
    asset_ids: z.array(z.string()),
    url: z.string().trim().max(2048),
    file_path: z.string().trim().max(1024),
    timeout_seconds: z.coerce.number<number>().int().min(3, 'At least 3 seconds.').max(120, 'At most 120 seconds.'),
    reconnect: z.boolean(),
    loop: z.boolean(),
    // HTTP sources: headers some IPTV servers require.
    user_agent: z.string().trim().max(512, 'At most 512 characters.'),
    referer: z.string().trim().max(2048).refine((v) => !v || /^https?:\/\/\S+$/.test(v), 'Enter a full http(s) address.'),
  })
  .superRefine((v, ctx) => {
    const schemes: Record<string, string[]> = { hls: ['http:', 'https:'], rtmp: ['rtmp:', 'rtmps:'], srt: ['srt:'] }
    if (v.type === 'playlist') {
      if (!v.asset_ids.length) ctx.addIssue({ code: 'custom', path: ['asset_ids'], message: 'Choose at least one video.' })
      return
    }
    if (v.type === 'file') {
      if (!v.file_path) ctx.addIssue({ code: 'custom', path: ['file_path'], message: 'Enter the file path inside the media folder.' })
      return
    }
    if (!v.url) return // empty on edit keeps the stored URL; required on create (checked by the form)
    try {
      const u = new URL(v.url)
      if (!schemes[v.type].includes(u.protocol)) {
        ctx.addIssue({ code: 'custom', path: ['url'], message: `Use a ${schemes[v.type].map((s) => s.replace(':', '://')).join(' or ')} URL.` })
      }
    } catch {
      ctx.addIssue({ code: 'custom', path: ['url'], message: 'Enter a full URL.' })
    }
  })

export type SourceFormValues = z.infer<typeof sourceSchema>
