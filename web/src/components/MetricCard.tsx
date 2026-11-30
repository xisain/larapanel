import React from 'react'

interface MetricCardProps {
  label: string
  value: string
  sub: string
  percent: number
  accent?: 'rose' | 'sky' | 'amber' | 'emerald'
}

const barColors = {
  rose: 'bg-rose-500',
  sky: 'bg-sky-500',
  amber: 'bg-amber-500',
  emerald: 'bg-emerald-500',
}

export const MetricCard: React.FC<MetricCardProps> = ({
  label,
  value,
  sub,
  percent,
  accent = 'sky',
}) => {
  const clamped = Math.max(0, Math.min(100, percent || 0))
  const color = clamped > 85 ? 'bg-rose-500' : barColors[accent]
  return (
    <div className="rounded-xl border border-slate-800 bg-slate-900/60 p-4">
      <div className="flex items-center justify-between">
        <span className="text-xs font-medium uppercase tracking-wider text-slate-400">{label}</span>
        <span className="text-xs font-mono text-slate-400">{clamped.toFixed(1)}%</span>
      </div>
      <div className="mt-2 text-2xl font-semibold tracking-tight text-white">{value}</div>
      <div className="mt-1 text-xs text-slate-400">{sub}</div>
      <div className="mt-3 h-1.5 w-full overflow-hidden rounded-full bg-slate-800">
        <div className={`h-full transition-all duration-300 ${color}`} style={{ width: `${clamped}%` }} />
      </div>
    </div>
  )
}
