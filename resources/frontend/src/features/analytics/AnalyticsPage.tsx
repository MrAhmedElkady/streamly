import { format, subDays } from 'date-fns'
import { Download } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Bar, BarChart, CartesianGrid, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts'
import { Page, PageHeader } from '@/components/PageHeader'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { ToggleGroup, ToggleGroupItem } from '@/components/ui/toggle-group'
import { MetricChart } from '@/features/servers/MetricChart'
import { api } from '@/lib/api'
import { formatBitrate, formatBytes, formatDuration } from '@/lib/format'
import { platformLabel } from '@/features/destinations/api'
import type { DestinationPlatform } from '@/types/api'

interface Summary {
  totals: { Runs: number; Broadcasts: number; Failed: number; Successful: number; StreamSeconds: number; AvgRunSeconds: number; AvgBitrateKbps: number }
  days: { day: string; stream_hours: number; runs: number; failures: number }[]
  destinations: { destination_id: string; name: string; platform: DestinationPlatform; runs: number; failed: number; reconnects: number; bytes_sent: number; reliability: number }[]
  host: { at: string; cpu_percent: number; ram_percent: number; net_tx_mbps: number }[]
}

const RANGES = { '1': 1, '7': 7, '30': 30, '90': 90 } as const

export function AnalyticsPage() {
  const [range, setRange] = useState<keyof typeof RANGES>('7')
  const { from, to } = useMemo(() => {
    const to = new Date()
    return { from: subDays(to, RANGES[range]), to }
  }, [range])
  const qs = `from=${encodeURIComponent(from.toISOString())}&to=${encodeURIComponent(to.toISOString())}`
  const { data, isPending } = useQuery({ queryKey: ['analytics', range], queryFn: () => api.get<Summary>(`analytics?${qs}`) })
  const t = data?.totals
  const successRate = t && t.Runs ? (t.Successful / t.Runs) * 100 : 0

  return (
    <>
      <PageHeader
        title="Analytics"
        description="Streaming time, reliability and server load over the period you choose."
        actions={
          <div className="flex flex-wrap items-center gap-2">
            <ToggleGroup type="single" variant="outline" size="sm" value={range} onValueChange={(v) => v && setRange(v as keyof typeof RANGES)} aria-label="Period">
              {[['1', '24 h'], ['7', '7 days'], ['30', '30 days'], ['90', '90 days']].map(([v, l]) => <ToggleGroupItem key={v} value={v} className="px-3 text-xs">{l}</ToggleGroupItem>)}
            </ToggleGroup>
            <Button variant="outline" size="sm" asChild><a href={`/api/v1/analytics/runs.csv?${qs}`}><Download /> Export<span className="hidden sm:inline"> runs (CSV)</span></a></Button>
          </div>
        }
      />
      <Page>
        {isPending || !data ? <Skeleton className="h-96 w-full" /> : (
          <div className="space-y-6">
            <dl className="grid grid-cols-2 overflow-hidden rounded-lg border border-border bg-surface md:grid-cols-5">
              {[
                ['Streaming time', formatDuration(t!.StreamSeconds * 1000)],
                ['Runs', `${t!.Runs}`],
                ['Success rate', t!.Runs ? `${successRate.toFixed(0)}%` : '—'],
                ['Average run', t!.AvgRunSeconds ? formatDuration(t!.AvgRunSeconds * 1000) : '—'],
                ['Average bitrate', formatBitrate(t!.AvgBitrateKbps)],
              ].map(([label, value]) => (
                <div key={label} className="border-r border-b border-border px-5 py-4 last:border-r-0 md:border-b-0">
                  <dt className="text-xs text-muted-foreground">{label}</dt>
                  <dd className="display tabular mt-1 text-2xl font-medium">{value}</dd>
                </div>
              ))}
            </dl>

            <div className="grid gap-6 lg:grid-cols-2">
              <section className="rounded-lg border border-border bg-surface p-4" aria-labelledby="hours-title">
                <h2 id="hours-title" className="mb-3 text-sm font-medium">Streaming hours per day</h2>
                <DayBars data={data.days} dataKey="stream_hours" label="Hours" format={(v) => `${v.toFixed(1)} h`} />
              </section>
              <section className="rounded-lg border border-border bg-surface p-4" aria-labelledby="fail-title">
                <h2 id="fail-title" className="mb-3 text-sm font-medium">Failed runs per day</h2>
                <DayBars data={data.days} dataKey="failures" label="Failures" format={(v) => `${v}`} />
              </section>
            </div>

            <section className="overflow-x-auto rounded-lg border border-border bg-surface" aria-labelledby="dest-rel">
              <h2 id="dest-rel" className="border-b border-border px-4 py-2.5 text-sm font-medium">Destination reliability</h2>
              {!data.destinations.length ? <p className="px-4 py-6 text-sm text-muted-foreground">No destination was used in this period.</p> : (
                <table className="w-full min-w-[36rem] text-[0.8125rem]">
                  <thead><tr className="border-b border-border text-left text-xs text-muted-foreground">
                    <th className="px-4 py-2 font-medium">Destination</th><th className="px-4 py-2 text-right font-medium">Runs</th>
                    <th className="px-4 py-2 text-right font-medium">Failed</th><th className="px-4 py-2 text-right font-medium">Reconnects</th>
                    <th className="px-4 py-2 text-right font-medium">Sent</th><th className="px-4 py-2 font-medium">Runs without problems</th>
                  </tr></thead>
                  <tbody>
                    {data.destinations.map((d) => (
                      <tr key={d.destination_id} className="h-[var(--row-h)] border-b border-border last:border-b-0">
                        <td className="px-4">{d.name} <span className="text-xs text-muted-foreground">{platformLabel(d.platform)}</span></td>
                        <td className="tabular px-4 text-right">{d.runs}</td>
                        <td className="tabular px-4 text-right">{d.failed}</td>
                        <td className="tabular px-4 text-right">{d.reconnects}</td>
                        <td className="tabular px-4 text-right">{formatBytes(d.bytes_sent)}</td>
                        <td className="px-4">
                          <div className="flex items-center gap-2">
                            <div className="h-1.5 w-28 overflow-hidden rounded-full bg-surface-sunken"><div className="h-full bg-brand" style={{ width: `${d.reliability * 100}%` }} /></div>
                            <span className="tabular text-xs">{(d.reliability * 100).toFixed(0)}%</span>
                          </div>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              )}
            </section>

            <section className="rounded-lg border border-border bg-surface p-4" aria-labelledby="host-title">
              <h2 id="host-title" className="mb-3 text-sm font-medium">Server load</h2>
              <div className="grid gap-4 md:grid-cols-3">
                <div><p className="mb-1 text-2xs text-subtle-foreground">CPU %</p><MetricChart data={data.host} dataKey="cpu_percent" unit="%" max={100} label="CPU" /></div>
                <div><p className="mb-1 text-2xs text-subtle-foreground">Memory %</p><MetricChart data={data.host} dataKey="ram_percent" unit="%" max={100} label="Memory" /></div>
                <div><p className="mb-1 text-2xs text-subtle-foreground">Upload (Mb/s)</p><MetricChart data={data.host} dataKey="net_tx_mbps" label="Upload" format={(v) => `${v.toFixed(1)}`} /></div>
              </div>
            </section>
          </div>
        )}
      </Page>
    </>
  )
}

function DayBars<T extends { day: string }>({ data, dataKey, label, format: fmt }: { data: T[]; dataKey: keyof T & string; label: string; format: (v: number) => string }) {
  return (
    <div className="h-48" role="img" aria-label={label}>
      <ResponsiveContainer width="100%" height="100%">
        <BarChart data={data} margin={{ top: 4, right: 4, bottom: 0, left: 0 }}>
          <CartesianGrid stroke="var(--border)" strokeDasharray="2 4" vertical={false} />
          <XAxis dataKey="day" tickFormatter={(d) => format(new Date(`${d}T00:00:00`), 'd MMM')} stroke="var(--subtle-foreground)" tick={{ fontSize: 10 }} tickLine={false} axisLine={{ stroke: 'var(--border)' }} minTickGap={16} />
          <YAxis width={36} allowDecimals={false} stroke="var(--subtle-foreground)" tick={{ fontSize: 10 }} tickLine={false} axisLine={false} />
          <Tooltip cursor={{ fill: 'var(--accent)' }} contentStyle={{ background: 'var(--surface-raised)', border: '1px solid var(--border)', borderRadius: 6, fontSize: 12 }}
            formatter={(v) => [fmt(Number(v)), label]} labelFormatter={(d) => format(new Date(`${d}T00:00:00`), 'EEE d MMM')} />
          <Bar dataKey={dataKey as string} fill="var(--accent-color)" radius={[4, 4, 0, 0]} maxBarSize={28} isAnimationActive={false} />
        </BarChart>
      </ResponsiveContainer>
    </div>
  )
}
