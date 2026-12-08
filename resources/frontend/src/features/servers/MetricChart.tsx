import { format } from 'date-fns'
import { Line, LineChart, ResponsiveContainer, Tooltip, XAxis, YAxis, CartesianGrid } from 'recharts'
import { parseTime } from '@/lib/format'

/**
 * Small single-series line chart (one axis, no legend; the caption names the
 * series). Used for CPU, memory and network history.
 */
export function MetricChart<T extends { at: string }>({ data, dataKey, unit, max, format: fmt, label }: {
  data: T[]
  dataKey: keyof T & string
  unit?: string
  max?: number
  format?: (v: number) => string
  label: string
}) {
  const f = fmt ?? ((v: number) => `${v.toFixed(0)}${unit ?? ''}`)
  if (data.length < 2) return <div className="grid h-36 place-items-center text-xs text-muted-foreground">Collecting data…</div>
  return (
    <div className="h-36" role="img" aria-label={`${label}, latest ${f(Number(data[data.length - 1][dataKey]))}`}>
      <ResponsiveContainer width="100%" height="100%">
        <LineChart data={data.map((d) => ({ ...d, t: parseTime(d.at).getTime() }))} margin={{ top: 6, right: 8, bottom: 0, left: 0 }}>
          <CartesianGrid stroke="var(--border)" strokeDasharray="2 4" vertical={false} />
          <XAxis dataKey="t" type="number" scale="time" domain={['dataMin', 'dataMax']} tickFormatter={(t) => format(t, 'HH:mm')}
            stroke="var(--subtle-foreground)" tick={{ fontSize: 10 }} tickLine={false} axisLine={{ stroke: 'var(--border)' }} minTickGap={40} />
          <YAxis width={44} domain={[0, max ?? 'auto']} stroke="var(--subtle-foreground)" tick={{ fontSize: 10 }} tickLine={false} axisLine={false} tickFormatter={f} />
          <Tooltip cursor={{ stroke: 'var(--muted-foreground)', strokeWidth: 1 }}
            contentStyle={{ background: 'var(--surface-raised)', border: '1px solid var(--border)', borderRadius: 6, fontSize: 12 }}
            labelFormatter={(t) => format(Number(t), 'HH:mm')} formatter={(v) => [f(Number(v)), label]} />
          <Line type="monotone" dataKey={dataKey} stroke="var(--accent-color)" strokeWidth={2} dot={false} isAnimationActive={false} activeDot={{ r: 4, strokeWidth: 2, stroke: 'var(--surface)' }} />
        </LineChart>
      </ResponsiveContainer>
    </div>
  )
}
