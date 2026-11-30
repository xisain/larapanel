import React, { useEffect, useRef } from 'react'

interface TerminalLogProps {
  lines: string[]
  title?: string
  statusBadge?: string
}

export const TerminalLog: React.FC<TerminalLogProps> = ({ lines, title = 'Output', statusBadge }) => {
  const bottomRef = useRef<HTMLDivElement>(null)

  useEffect(() => {
    bottomRef.current?.scrollIntoView({ behavior: 'smooth' })
  }, [lines.length])

  return (
    <div className="overflow-hidden rounded-xl border border-slate-800 bg-slate-950">
      <div className="flex items-center justify-between border-b border-slate-800 bg-slate-900/70 px-4 py-2">
        <div className="flex items-center gap-2">
          <span className="h-2.5 w-2.5 rounded-full bg-rose-500/70" />
          <span className="h-2.5 w-2.5 rounded-full bg-amber-500/70" />
          <span className="h-2.5 w-2.5 rounded-full bg-emerald-500/70" />
          <span className="ml-2 text-xs font-medium text-slate-300">{title}</span>
        </div>
        {statusBadge && (
          <span className="rounded bg-slate-800 px-2 py-0.5 text-[11px] font-medium uppercase text-slate-300">
            {statusBadge}
          </span>
        )}
      </div>
      <div className="max-h-96 overflow-y-auto p-4 font-mono text-xs leading-relaxed text-slate-200 space-y-0.5">
        {lines.length === 0 ? (
          <div className="text-slate-500">Waiting for output...</div>
        ) : (
          lines.map((line, idx) => (
            <div
              key={idx}
              className={
                line.includes('ERROR:')
                  ? 'text-rose-400 whitespace-pre-wrap break-all'
                  : line.includes('==>')
                  ? 'text-sky-300 font-semibold whitespace-pre-wrap break-all'
                  : 'whitespace-pre-wrap break-all'
              }
            >
              {line}
            </div>
          ))
        )}
        <div ref={bottomRef} />
      </div>
    </div>
  )
}
