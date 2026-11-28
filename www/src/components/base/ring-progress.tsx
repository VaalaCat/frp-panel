import * as React from "react"

// RingProgress 按实际数量绘制连续弧段，并给调用方保留中心读数的位置。
export function RingProgress({
  segments,
  total,
  label,
  className,
  children,
}: {
  segments: readonly { value: number; className: string }[]
  total: number
  label?: string
  className?: string
  children?: React.ReactNode
}) {
  // 1. 用百分比定位每段弧长和起点，剩余部分显示为底轨。
  let offset = 0
  const arcs = []
  for (const { value, className } of segments) {
    const length =
      total > 0 ? Math.min(100 - offset, Math.max(0, (100 * value) / total)) : 0
    const start = offset
    offset += length
    if (length > 0) arcs.push({ length, start, className })
  }

  // 2. 状态环和容量环共享相同的比例与零值表达。
  return (
    <span
      className={`relative inline-grid shrink-0 place-items-center ${className ?? ""}`}
      role={label ? "img" : undefined}
      aria-label={label}
      aria-hidden={label ? undefined : true}
    >
      <svg
        viewBox="0 0 100 100"
        className="absolute inset-0 size-full"
        aria-hidden
      >
        {label && <title>{label}</title>}
        <g
          fill="none"
          stroke="currentColor"
          strokeWidth="9"
          transform="rotate(-90 50 50)"
        >
          <circle cx="50" cy="50" r="44" opacity=".15" />
          {arcs.map(({ length, start, className }) => (
            <circle
              key={start}
              cx="50"
              cy="50"
              r="44"
              pathLength="100"
              strokeDasharray={`${length} ${100 - length}`}
              strokeDashoffset={-start}
              className={className}
            />
          ))}
        </g>
      </svg>
      {children}
    </span>
  )
}
