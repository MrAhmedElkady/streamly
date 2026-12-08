import { format } from 'date-fns'
import { Area, AreaChart, CartesianGrid, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts'
import { formatBitrate } from '@/lib/format'

export interface BitratePoint {
  t: number // epoch ms
  kbps: number
}

/**
 * Single series: outgoing bitrate over time. One axis, no legend (the title
 * names the series), 2px line in the accent color, recessive grid,
 * crosshair tooltip.
 */
export function BitrateChart({ points }: { points: BitratePoint[] }) {
  if (points.length < 2) {
    return <div className="grid h-48 place-items-center text-sm text-muted-foreground">The chart starts once the broadcast is live.</div>
  }
  return (
    <div className="h-48" role="img" aria-label={`Outgoing bitrate, latest ${formatBitrate(points[points.length - 1].kbps)}`}>
      <ResponsiveContainer width="100%" height="100%">
        <AreaChart data={points} margin={{ top: 8, right: 8, bottom: 0, left: 0 }}>
          <defs>
            <linearGradient id="bitrate-fill" x1="0" y1="0" x2="0" y2="1">
              <stop offset="0%" stopColor="var(--accent-color)" stopOpacity={0.18} />
              <stop offset="100%" stopColor="var(--accent-color)" stopOpacity={0} />
            </linearGradient>
          </defs>
          <CartesianGrid stroke="var(--border)" strokeDasharray="2 4" vertical={false} />
          <XAxis
            dataKey="t" type="number" scale="time" domain={['dataMin', 'dataMax']}
            tickFormatter={(t) => format(t, 'HH:mm:ss')} stroke="var(--subtle-foreground)" tick={{ fontSize: 11 }}
            tickLine={false} axisLine={{ stroke: 'var(--border)' }} minTickGap={48}
          />
          <YAxis
            width={56} stroke="var(--subtle-foreground)" tick={{ fontSize: 11 }} tickLine={false} axisLine={false}
            tickFormatter={(v) => (v >= 1000 ? `${(v / 1000).toFixed(1)}M` : `${v}k`)}
          />
          <Tooltip
            cursor={{ stroke: 'var(--muted-foreground)', strokeWidth: 1 }}
            contentStyle={{ background: 'var(--surface-raised)', border: '1px solid var(--border)', borderRadius: 6, fontSize: 12 }}
            labelStyle={{ color: 'var(--muted-foreground)' }}
            itemStyle={{ color: 'var(--foreground)' }}
            labelFormatter={(t) => format(Number(t), 'HH:mm:ss')}
            formatter={(v) => [formatBitrate(Number(v)), 'Bitrate']}
          />
          <Area type="monotone" dataKey="kbps" stroke="var(--accent-color)" strokeWidth={2} fill="url(#bitrate-fill)" isAnimationActive={false} dot={false} activeDot={{ r: 4, strokeWidth: 2, stroke: 'var(--surface)' }} />
        </AreaChart>
      </ResponsiveContainer>
    </div>
  )
}
