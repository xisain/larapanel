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
    <div className="overflow-hidden rounded-xl border-2 border-black bg-[#111111] shadow-[4px_4px_0px_0px_#000]">
      <div className="flex items-center justify-between border-b-2 border-black bg-[#FFE135] px-4 py-2">
        <div className="flex items-center gap-2">
          <span className="h-3 w-3 rounded-full border-2 border-black bg-[#FF6B6B]" />
          <span className="h-3 w-3 rounded-full border-2 border-black bg-white" />
          <span className="h-3 w-3 rounded-full border-2 border-black bg-[#7BF1A8]" />
          <span className="ml-2 text-xs font-extrabold uppercase tracking-wider text-black">{title}</span>
        </div>
        {statusBadge && (
          <span className="rounded border-2 border-black bg-white px-2 py-0.5 font-mono text-[11px] font-bold uppercase text-black">
            {statusBadge}
          </span>
        )}
      </div>
      <div className="max-h-96 overflow-y-auto p-4 font-mono text-xs leading-relaxed text-neutral-100 space-y-0.5">
        {lines.length === 0 ? (
          <div className="text-neutral-500">Waiting for output...</div>
        ) : (
          lines.map((line, idx) => (
            <div
              key={idx}
              className={
                line.includes('ERROR:')
                  ? 'text-[#FF6B6B] font-bold whitespace-pre-wrap break-all'
                  : line.includes('==>')
                  ? 'text-[#FFE135] font-bold whitespace-pre-wrap break-all'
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
