const WIDTH = 100
const HEIGHT = 32

/** A trend without axes, for a number card. */
export default function Spark({
  data,
  label,
}: {
  /** At least one value, oldest first. */
  data: number[]
  label: string
}) {
  const max = Math.max(...data, 1)
  const points = data.map((value, index) => ({
    x: (index / Math.max(1, data.length - 1)) * WIDTH,
    y: HEIGHT - (value / max) * HEIGHT,
  }))
  const line = points.map(({ x, y }) => `${x},${y}`).join(" ")
  const last = points[points.length - 1]

  return (
    <span
      role="img"
      aria-label={label}
      className="relative mt-3 mr-1 mb-1 block h-8"
    >
      <svg
        viewBox={`0 0 ${WIDTH} ${HEIGHT}`}
        preserveAspectRatio="none"
        aria-hidden="true"
        className="absolute inset-0 size-full overflow-visible"
      >
        <polygon
          points={`0,${HEIGHT} ${line} ${WIDTH},${HEIGHT}`}
          className="fill-foreground"
          opacity="0.06"
        />
        <polyline
          points={line}
          className="fill-none stroke-foreground"
          strokeWidth="1.5"
          strokeLinejoin="round"
          vectorEffect="non-scaling-stroke"
        />
      </svg>
      <span
        aria-hidden="true"
        className="absolute size-2 -translate-x-1/2 -translate-y-1/2 rounded-full bg-foreground ring-2 ring-card"
        style={{ left: `${last.x}%`, top: `${(last.y / HEIGHT) * 100}%` }}
      />
    </span>
  )
}
