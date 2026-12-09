import React from 'react'

interface MetricCardProps {
  label: string
  value: string
  sub: string
  percent: number
  accent?: 'rose' | 'sky' | 'amber' | 'emerald'
}

const accentBg = {
  rose: 'bg-[#FF6B6B]',
  sky: 'bg-[#7DD3FC]',
  amber: 'bg-[#FFE135]',
  emerald: 'bg-[#7BF1A8]',
}

export const MetricCard: React.FC<MetricCardProps> = ({
  label,
  value,
  sub,
  percent,
  accent = 'sky',
}) => {
  const clamped = Math.max(0, Math.min(100, percent || 0))
  const barColor = clamped > 85 ? 'bg-[#FF6B6B]' : accentBg[accent]
  return (
    <div className="nb-card overflow-hidden">
      <div className={`flex items-center justify-between border-b-2 border-black px-4 py-2 ${accentBg[accent]}`}>
        <span className="text-[11px] font-extrabold uppercase tracking-wider text-black">{label}</span>
        <span className="rounded border-2 border-black bg-white px-1.5 py-0.5 font-mono text-[11px] font-bold text-black">
          {clamped.toFixed(1)}%
        </span>
      </div>
      <div className="p-4">
        <div className="text-2xl font-extrabold tracking-tight text-black">{value}</div>
        <div className="mt-0.5 text-xs font-medium text-neutral-600">{sub}</div>
        <div className="mt-3 h-3 w-full overflow-hidden rounded-md border-2 border-black bg-[#F6F2E9]">
          <div className={`h-full border-r-2 border-black transition-all duration-300 ${barColor}`} style={{ width: `${clamped}%` }} />
        </div>
      </div>
    </div>
  )
}
