import { useQuery } from '@tanstack/react-query'
import { Bot, Check, ChevronRight, Copy, KeyRound, Loader2, Play, Radio, Search, ShieldAlert, Terminal } from 'lucide-react'
import { useMemo, useState } from 'react'
import { Link } from 'react-router'
import { Page, PageHeader } from '@/components/PageHeader'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Skeleton } from '@/components/ui/skeleton'
import { Textarea } from '@/components/ui/textarea'
import { csrfForForm } from '@/lib/api'
import { cn } from '@/lib/utils'

// ---- OpenAPI shapes (only what the page reads)

interface Schema {
  type?: string | string[]
  $ref?: string
  description?: string
  enum?: string[]
  format?: string
  items?: Schema
  properties?: Record<string, Schema>
  required?: string[]
  minLength?: number
  maximum?: number
  minimum?: number
  writeOnly?: boolean
}
interface Operation {
  summary: string
  description?: string
  operationId: string
  tags: string[]
  parameters?: ({ name: string; in: string; required?: boolean } | { $ref: string })[]
  requestBody?: { content: { 'application/json': { schema: Schema } } }
  'x-permission'?: string
  'x-example-response'?: unknown
  security?: unknown[]
}
interface Spec {
  info: { title: string; version: string }
  tags: { name: string; description: string }[]
  paths: Record<string, Record<string, Operation>>
  components: { schemas: Record<string, Schema> }
}
interface Op { method: string; path: string; op: Operation }

const METHOD_STYLE: Record<string, string> = {
  get: 'bg-status-scheduled/15 text-status-scheduled',
  post: 'bg-status-live/15 text-status-live',
  put: 'bg-status-warn/15 text-status-warn',
  delete: 'bg-status-fail/15 text-status-fail',
}

function resolve(spec: Spec, s?: Schema): Schema | undefined {
  if (s?.$ref) return spec.components.schemas[s.$ref.split('/').pop()!]
  return s
}

function typeOf(s: Schema): string {
  const t = Array.isArray(s.type) ? s.type.filter((x) => x !== 'null').join(' | ') + (s.type.includes('null') ? ' | null' : '') : s.type ?? 'any'
  if (t === 'array' && s.items) return `${typeOf(s.items)}[]`
  return s.enum ? s.enum.map((e) => `"${e}"`).join(' | ') : t
}

/** A sample body built from the schema, for curl and Try it. */
function example(spec: Spec, s?: Schema, depth = 0): unknown {
  const r = resolve(spec, s)
  if (!r || depth > 3) return null
  if (r.enum) return r.enum[0]
  const t = Array.isArray(r.type) ? r.type.find((x) => x !== 'null') : r.type
  switch (t) {
    case 'object': {
      const out: Record<string, unknown> = {}
      for (const [k, v] of Object.entries(r.properties ?? {})) out[k] = example(spec, v, depth + 1)
      return out
    }
    case 'array': return r.items ? [example(spec, r.items, depth + 1)].filter((x) => x !== null && x !== '') : []
    case 'integer': return r.minimum ?? 0
    case 'boolean': return false
    case 'string': return r.format === 'uuid' ? '01a20000-0000-7000-8000-000000000000' : r.format === 'email' ? 'you@example.com' : ''
  }
  return null
}

function useCopy() {
  const [copied, setCopied] = useState<string | null>(null)
  return { copied, copy: (key: string, text: string) => { void navigator.clipboard.writeText(text); setCopied(key); setTimeout(() => setCopied(null), 1500) } }
}

function CodeBlock({ code, id }: { code: string; id: string }) {
  const { copied, copy } = useCopy()
  return (
    <div className="group relative">
      <pre className="overflow-x-auto rounded-md border border-border bg-surface-sunken p-3 font-mono text-xs leading-relaxed">{code}</pre>
      <Button variant="ghost" size="icon-sm" className="absolute top-1.5 right-1.5 opacity-70 hover:opacity-100" aria-label="Copy" onClick={() => copy(id, code)}>
        {copied === id ? <Check /> : <Copy />}
      </Button>
    </div>
  )
}

const slug = (s: string) => s.toLowerCase().replace(/[^a-z0-9]+/g, '-')

export function ApiDocsPage() {
  const spec = useQuery({ queryKey: ['openapi'], queryFn: () => fetch('/api/openapi.json').then((r) => r.json() as Promise<Spec>), staleTime: Infinity })
  const [q, setQ] = useState('')
  const origin = window.location.origin

  const groups = useMemo(() => {
    if (!spec.data) return []
    const ops: Op[] = []
    for (const [path, methods] of Object.entries(spec.data.paths)) {
      for (const [method, op] of Object.entries(methods)) ops.push({ method, path, op })
    }
    const needle = q.trim().toLowerCase()
    const match = (o: Op) => !needle || `${o.method} ${o.path} ${o.op.summary} ${o.op['x-permission'] ?? ''}`.toLowerCase().includes(needle)
    return spec.data.tags
      .map((t) => ({ ...t, ops: ops.filter((o) => o.op.tags[0] === t.name && match(o)) }))
      .filter((g) => g.ops.length > 0)
  }, [spec.data, q])

  const intro = [
    { id: 'start', label: 'Getting started' }, { id: 'auth', label: 'Authentication' }, { id: 'errors', label: 'Errors and limits' },
    { id: 'realtime', label: 'Live updates' }, { id: 'mcp', label: 'AI agents (MCP)' },
  ]

  return (
    <>
      <PageHeader title="API reference" description={`Everything the panel does, for your scripts, bots and AI agents. ${spec.data ? `${spec.data.info.title} ${spec.data.info.version}.` : ''}`}
        actions={<Button variant="outline" size="sm" asChild><a href="/api/openapi.json" target="_blank" rel="noreferrer">OpenAPI JSON</a></Button>} />
      <Page>
        <div className="grid gap-8 lg:grid-cols-[13rem_minmax(0,1fr)]">
          {/* Contents: a sidebar on wide screens, a scrolling strip on phones */}
          <nav aria-label="Contents" className="no-scrollbar flex min-w-0 gap-1 overflow-x-auto lg:sticky lg:top-4 lg:h-[calc(100dvh-9rem)] lg:flex-col lg:overflow-y-auto">
            {intro.map((s) => <a key={s.id} href={`#${s.id}`} className="shrink-0 rounded-md px-2.5 py-1.5 text-[0.8125rem] text-muted-foreground hover:bg-accent hover:text-foreground">{s.label}</a>)}
            <div className="my-1 hidden h-px bg-border lg:block" />
            {groups.map((g) => (
              <a key={g.name} href={`#${slug(g.name)}`} className="flex shrink-0 items-center justify-between gap-2 rounded-md px-2.5 py-1.5 text-[0.8125rem] text-muted-foreground hover:bg-accent hover:text-foreground">
                {g.name}<span className="tabular text-2xs text-subtle-foreground">{g.ops.length}</span>
              </a>
            ))}
          </nav>

          <div className="min-w-0 space-y-10">
            <section id="start" className="scroll-mt-4 space-y-3">
              <h2 className="text-lg font-semibold">Getting started</h2>
              <p className="text-sm text-muted-foreground">
                The API lives at <code className="rounded bg-muted px-1 font-mono text-xs">{origin}/api/v1</code>. Make a token in{' '}
                <Link to="/settings" className="text-brand hover:underline">Settings → API tokens</Link>, then send it with every request.
                Responses are JSON: <code className="font-mono text-xs">{'{"data": …}'}</code> on success.
              </p>
              <CodeBlock id="start" code={`TOKEN=stly_your_token\n\n# what's on air\ncurl -H "Authorization: Bearer $TOKEN" ${origin}/api/v1/broadcasts?status=live\n\n# go live\ncurl -X POST -H "Authorization: Bearer $TOKEN" ${origin}/api/v1/broadcasts/BROADCAST_ID/start`} />
            </section>

            <section id="auth" className="scroll-mt-4 space-y-3">
              <h2 className="flex items-center gap-2 text-lg font-semibold"><KeyRound className="size-4" /> Authentication</h2>
              <ul className="list-disc space-y-1.5 pl-5 text-sm text-muted-foreground">
                <li><b className="text-foreground">API tokens</b> (<code className="font-mono text-xs">Authorization: Bearer stly_…</code>) for anything that isn't the browser. No cookie or CSRF token is needed.</li>
                <li>A token acts as the user who made it: it sees the same account (and team) and can do what its scope allows — <i>control</i>, <i>read only</i> or <i>full</i>. Tokens never manage tokens or accounts.</li>
                <li>Each endpoint below shows the permission it needs. A customer token only ever sees its own account's data; ids from other accounts answer 404.</li>
              </ul>
            </section>

            <section id="errors" className="scroll-mt-4 space-y-3">
              <h2 className="text-lg font-semibold">Errors and limits</h2>
              <p className="text-sm text-muted-foreground">Errors have a code, a message written for people, and per-field messages on validation errors:</p>
              <CodeBlock id="err" code={`HTTP/1.1 422 Unprocessable Entity\n{"error": {"code": "validation_failed", "message": "Please correct the highlighted fields.",\n  "fields": {"name": ["Enter a name up to 120 characters."]}, "request_id": "01a2…"}}`} />
              <div className="grid gap-2 text-[0.8125rem] sm:grid-cols-2">
                {[['401', 'No or bad token'], ['403', 'The token or role lacks the permission'], ['404', 'Not found, or not in your account'], ['409', 'Can\'t do it now (e.g. already running, plan limit)'], ['422', 'Invalid input (see fields)'], ['429', '600 requests a minute per address']].map(([c, t]) => (
                  <div key={c} className="flex gap-3 rounded-md border border-border px-3 py-2"><span className="tabular font-mono font-medium">{c}</span><span className="text-muted-foreground">{t}</span></div>
                ))}
              </div>
            </section>

            <section id="realtime" className="scroll-mt-4 space-y-3">
              <h2 className="flex items-center gap-2 text-lg font-semibold"><Radio className="size-4" /> Live updates</h2>
              <p className="text-sm text-muted-foreground">
                Open a WebSocket to <code className="font-mono text-xs">{origin.replace(/^http/, 'ws')}/ws</code> with the same Authorization header and subscribe to topics.
                Staff use <code className="font-mono text-xs">overview</code>; customers use <code className="font-mono text-xs">overview:ACCOUNT_ID</code> (from GET /account, <code className="font-mono text-xs">tenant_id</code>).
              </p>
              <CodeBlock id="ws" code={`→ {"type":"subscribe","topic":"broadcast:BROADCAST_ID"}\n← {"type":"subscribed","topic":"broadcast:BROADCAST_ID"}\n← {"topic":"broadcast:…","type":"broadcast.status","data":{"status":"live"}}\n← {"topic":"broadcast:…","type":"run.progress","data":{"progress":{"fps":30,"bitrate_kbps":4512}}}`} />
            </section>

            <section id="mcp" className="scroll-mt-4 space-y-3">
              <h2 className="flex items-center gap-2 text-lg font-semibold"><Bot className="size-4" /> AI agents (MCP)</h2>
              <p className="text-sm text-muted-foreground">
                Streamly is a Model Context Protocol server at <code className="font-mono text-xs">{origin}/mcp</code>. Connect Claude, Cursor or any MCP client with an API token,
                then ask in plain words: “what's on air?”, “restart the match broadcast”, “schedule News 24/7 every Friday at 8 pm”. The agent can do exactly what the token allows.
              </p>
              <p className="text-xs font-medium text-muted-foreground">Claude Code</p>
              <CodeBlock id="mcp-cc" code={`claude mcp add --transport http streamly ${origin}/mcp \\\n  --header "Authorization: Bearer stly_your_token"`} />
              <p className="text-xs font-medium text-muted-foreground">Claude Desktop, Cursor and other clients (mcp.json)</p>
              <CodeBlock id="mcp-json" code={JSON.stringify({ mcpServers: { streamly: { type: 'http', url: `${origin}/mcp`, headers: { Authorization: 'Bearer stly_your_token' } } } }, null, 2)} />
              <p className="text-xs text-muted-foreground">
                Tools: get_account, list_broadcasts, get_broadcast, start/stop/restart_broadcast, get_broadcast_logs, create_broadcast, list_sources, add_source, check_source,
                list_destinations, list_encoding_profiles, list/create/delete_schedule, get/set_live_text, get_analytics, get_recent_events.
                Use a <i>control</i> token for an agent that should only start and stop broadcasts.
              </p>
            </section>

            <div className="sticky top-0 z-10 -mx-1 bg-background/90 px-1 py-2 backdrop-blur">
              <div className="relative">
                <Search className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground" />
                <Input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Search endpoints: start, sources, schedule…" className="pl-9" aria-label="Search endpoints" />
              </div>
            </div>

            {spec.isPending && <Skeleton className="h-96 w-full" />}
            {spec.data && groups.map((g) => (
              <section key={g.name} id={slug(g.name)} className="scroll-mt-16 space-y-3">
                <div>
                  <h2 className="text-lg font-semibold">{g.name}</h2>
                  <p className="text-sm text-muted-foreground">{g.description}</p>
                </div>
                <div className="space-y-2">
                  {g.ops.map((o) => <OperationCard key={o.op.operationId} spec={spec.data!} o={o} origin={origin} />)}
                </div>
              </section>
            ))}
            {spec.data && groups.length === 0 && <p className="text-sm text-muted-foreground">No endpoint matches “{q}”.</p>}
          </div>
        </div>
      </Page>
    </>
  )
}

function OperationCard({ spec, o, origin }: { spec: Spec; o: Op; origin: string }) {
  const [open, setOpen] = useState(false)
  const body = resolve(spec, o.op.requestBody?.content['application/json']?.schema)
  const pathParams = [...o.path.matchAll(/\{(\w+)\}/g)].map((m) => m[1])
  const sample = body ? JSON.stringify(example(spec, body), null, 2) : ''
  const curl = [`curl -X ${o.method.toUpperCase()} "${origin}/api/v1${o.path}"`, `  -H "Authorization: Bearer $TOKEN"`,
    ...(body ? [`  -H "Content-Type: application/json"`, `  -d '${JSON.stringify(example(spec, body))}'`] : [])].join(' \\\n')
  const isPublic = Array.isArray(o.op.security) && o.op.security.length === 0
  return (
    <div className="rounded-lg border border-border bg-surface">
      <button type="button" onClick={() => setOpen(!open)} aria-expanded={open}
        className="flex w-full flex-wrap items-center gap-x-3 gap-y-1 px-4 py-2.5 text-left hover:bg-accent/40">
        <span className={cn('w-14 shrink-0 rounded px-1.5 py-0.5 text-center font-mono text-2xs font-semibold uppercase', METHOD_STYLE[o.method])}>{o.method}</span>
        <code className="min-w-0 font-mono text-[0.8125rem] break-all">{o.path}</code>
        <span className="min-w-0 flex-1 basis-full text-[0.8125rem] text-muted-foreground [overflow-wrap:anywhere] sm:basis-auto sm:truncate">{o.op.summary}</span>
        <ChevronRight className={cn('ml-auto size-4 shrink-0 text-muted-foreground transition-transform', open && 'rotate-90')} />
      </button>
      {open && (
        <div className="space-y-4 border-t border-border px-4 py-4">
          <div className="flex flex-wrap gap-2 text-xs">
            {o.op['x-permission'] ? <Badge variant="outline"><ShieldAlert className="size-3" /> needs {o.op['x-permission']}</Badge>
              : isPublic ? <Badge variant="outline">no sign-in needed</Badge> : <Badge variant="outline">any signed-in user or token</Badge>}
            <Badge variant="outline" className="font-mono">{o.op.operationId}</Badge>
          </div>
          {o.op.summary.length > 90 && <p className="text-sm text-muted-foreground [overflow-wrap:anywhere]">{o.op.summary}</p>}
          {pathParams.length > 0 && (
            <div className="space-y-1.5">
              <p className="text-xs font-medium text-muted-foreground">Path</p>
              {pathParams.map((p) => <p key={p} className="text-[0.8125rem]"><code className="font-mono">{p}</code> <span className="text-muted-foreground">— string, required</span></p>)}
            </div>
          )}
          {body && <BodyFields spec={spec} schema={body} />}
          <div className="space-y-1.5">
            <p className="flex items-center gap-1.5 text-xs font-medium text-muted-foreground"><Terminal className="size-3.5" /> Request</p>
            <CodeBlock id={o.op.operationId} code={curl} />
          </div>
          {o.op['x-example-response'] != null && (
            <div className="space-y-1.5">
              <p className="text-xs font-medium text-muted-foreground">Example response</p>
              <CodeBlock id={o.op.operationId + '-res'} code={JSON.stringify(o.op['x-example-response'], null, 2)} />
            </div>
          )}
          <TryIt o={o} pathParams={pathParams} sample={sample} />
        </div>
      )}
    </div>
  )
}

function BodyFields({ spec, schema }: { spec: Spec; schema: Schema }) {
  const props = Object.entries(schema.properties ?? {})
  if (!props.length) return null
  return (
    <div className="space-y-1.5">
      <p className="text-xs font-medium text-muted-foreground">JSON body {schema.description && <span className="font-normal">— {schema.description}</span>}</p>
      <div className="divide-y divide-border rounded-md border border-border">
        {props.map(([name, raw]) => {
          const s = resolve(spec, raw) ?? raw
          return (
            <div key={name} className="grid gap-1 px-3 py-2 text-[0.8125rem] sm:grid-cols-[11rem_1fr]">
              <div>
                <code className="font-mono font-medium">{name}</code>
                {schema.required?.includes(name) && <span className="ml-1.5 text-2xs text-status-fail">required</span>}
                <p className="font-mono text-2xs text-subtle-foreground">{typeOf(s)}</p>
              </div>
              <p className="text-muted-foreground">{s.description ?? (raw.$ref ? `See ${raw.$ref.split('/').pop()}` : '')}{s.writeOnly ? ' Never returned.' : ''}</p>
            </div>
          )
        })}
      </div>
    </div>
  )
}

function TryIt({ o, pathParams, sample }: { o: Op; pathParams: string[]; sample: string }) {
  const [open, setOpen] = useState(false)
  const [params, setParams] = useState<Record<string, string>>({})
  const [query, setQuery] = useState('')
  const [body, setBody] = useState(sample)
  const [token, setToken] = useState('')
  const [res, setRes] = useState<{ status: number; ms: number; text: string } | null>(null)
  const [busy, setBusy] = useState(false)
  const mutating = o.method !== 'get'
  const send = async () => {
    setBusy(true)
    const path = o.path.replace(/\{(\w+)\}/g, (_, k: string) => encodeURIComponent(params[k] ?? ''))
    const headers: Record<string, string> = { Accept: 'application/json' }
    if (mutating) headers['Content-Type'] = 'application/json'
    if (token.trim()) headers.Authorization = `Bearer ${token.trim()}`
    else if (mutating) headers['X-CSRF-TOKEN'] = await csrfForForm()
    const t0 = performance.now()
    try {
      const r = await fetch(`/api/v1${path}${query ? `?${query.replace(/^\?/, '')}` : ''}`, {
        method: o.method.toUpperCase(), headers, credentials: token.trim() ? 'omit' : 'same-origin',
        body: mutating && body.trim() ? body : undefined,
      })
      const text = await r.text()
      let pretty = text
      try { pretty = JSON.stringify(JSON.parse(text), null, 2) } catch { /* not JSON */ }
      setRes({ status: r.status, ms: Math.round(performance.now() - t0), text: pretty })
    } catch (e) {
      setRes({ status: 0, ms: 0, text: (e as Error).message })
    } finally {
      setBusy(false)
    }
  }
  if (!open) return <Button variant="outline" size="sm" onClick={() => setOpen(true)}><Play /> Try it</Button>
  return (
    <div className="space-y-3 rounded-md border border-dashed border-border p-3">
      <p className="text-xs text-status-warn">This calls your live server{mutating ? ' and changes real data' : ''}. It uses your session, or the token below.</p>
      {pathParams.map((p) => (
        <div key={p} className="space-y-1">
          <Label htmlFor={`${o.op.operationId}-${p}`} className="font-mono text-xs">{p}</Label>
          <Input id={`${o.op.operationId}-${p}`} value={params[p] ?? ''} onChange={(e) => setParams({ ...params, [p]: e.target.value })} spellCheck={false} />
        </div>
      ))}
      {!mutating && (
        <div className="space-y-1">
          <Label htmlFor={`${o.op.operationId}-q`} className="text-xs">Query string (optional)</Label>
          <Input id={`${o.op.operationId}-q`} value={query} onChange={(e) => setQuery(e.target.value)} placeholder="status=live&search=news" spellCheck={false} />
        </div>
      )}
      {mutating && sample && (
        <div className="space-y-1">
          <Label htmlFor={`${o.op.operationId}-b`} className="text-xs">Body</Label>
          <Textarea id={`${o.op.operationId}-b`} value={body} onChange={(e) => setBody(e.target.value)} rows={Math.min(14, body.split('\n').length + 1)} className="font-mono text-xs" spellCheck={false} />
        </div>
      )}
      <div className="space-y-1">
        <Label htmlFor={`${o.op.operationId}-t`} className="text-xs">API token (optional)</Label>
        <Input id={`${o.op.operationId}-t`} type="password" value={token} onChange={(e) => setToken(e.target.value)} placeholder="Empty: use your session" autoComplete="off" />
      </div>
      <Button size="sm" onClick={() => void send()} disabled={busy}>{busy ? <Loader2 className="animate-spin" /> : <Play />} Send</Button>
      {res && (
        <div className="space-y-1">
          <p className="text-xs"><span className={cn('tabular font-mono font-semibold', res.status >= 400 || res.status === 0 ? 'text-status-fail' : 'text-status-live')}>{res.status || 'Network error'}</span>
            <span className="text-muted-foreground"> · {res.ms} ms</span></p>
          <pre className="max-h-80 overflow-auto rounded-md bg-surface-sunken p-3 font-mono text-xs">{res.text}</pre>
        </div>
      )}
    </div>
  )
}
