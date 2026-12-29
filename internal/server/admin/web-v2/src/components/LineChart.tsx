import { useEffect, useRef, useState } from "react"

export interface ChartPoint {
  time: number
  value: number
}

interface LineChartProps {
  title: string
  /** At least one point, oldest first. */
  data: ChartPoint[]
  unit: string
  /** The top of the scale. The bottom is always zero. */
  max: number
  /** Names a point in time. The default is its time of day. */
  label?: (time: number) => string
}

const HEIGHT = 176

const clock = (time: number, seconds = false) =>
  new Date(time).toLocaleTimeString("en-GB", {
    hour: "2-digit",
    minute: "2-digit",
    second: seconds ? "2-digit" : undefined,
  })

const number = (value: number) => +value.toFixed(1)

/** One line over time. Pointing at it shows the exact value. */
export default function LineChart({
  title,
  data,
  unit,
  max,
  label,
}: LineChartProps) {
  const plot = useRef<HTMLDivElement>(null)
  const [width, setWidth] = useState(400)
  const [picked, setPicked] = useState<number | null>(null)

  useEffect(() => {
    if (!plot.current) return
    const observer = new ResizeObserver(([entry]) =>
      setWidth(entry.contentRect.width),
    )
    observer.observe(plot.current)
    return () => observer.disconnect()
  }, [])

  const last = data.length - 1
  const name = label ?? clock
  const x = (index: number) => (last ? (index / last) * width : 0)
  const y = (value: number) => HEIGHT - (value / max) * HEIGHT
  // A single reading has no line to draw yet, so it gets a dot.
  const marked = picked === null ? (last ? null : 0) : Math.min(picked, last)

  const pick = (event: React.PointerEvent<HTMLDivElement>) => {
    const { left } = event.currentTarget.getBoundingClientRect()
    const index = Math.round(((event.clientX - left) / width) * last)
    setPicked(Math.max(0, Math.min(last, index)))
  }

  return (
    <div className="p-5">
      <p className="sr-only">
        {title} is {number(data[last].value)} {unit} at {name(data[last].time)}.
      </p>
      <div
        aria-hidden="true"
        className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 text-xs text-muted-foreground"
      >
        <div className="flex h-44 flex-col justify-between text-right tabular-nums">
          <span className="-mt-2">
            {max} {unit}
          </span>
          <span>{max / 2}</span>
          <span className="-mb-2">0</span>
        </div>
        <div
          ref={plot}
          className="relative h-44 touch-pan-y"
          onPointerMove={pick}
          onPointerDown={pick}
          onPointerLeave={() => setPicked(null)}
        >
          <svg
            width={width}
            height={HEIGHT}
            className="absolute inset-0 overflow-visible"
          >
            {[0, HEIGHT / 2, HEIGHT].map((line) => (
              <line
                key={line}
                x2={width}
                y1={line}
                y2={line}
                className="stroke-border"
              />
            ))}
            {picked !== null && marked !== null && (
              <line
                x1={x(marked)}
                x2={x(marked)}
                y2={HEIGHT}
                className="stroke-input"
              />
            )}
            <polyline
              points={data
                .map((point, index) => `${x(index)},${y(point.value)}`)
                .join(" ")}
              className="fill-none stroke-foreground"
              strokeWidth="2"
              strokeLinejoin="round"
            />
            {marked !== null && (
              <circle
                cx={x(marked)}
                cy={y(data[marked].value)}
                r="5"
                className="fill-foreground stroke-background"
                strokeWidth="2"
              />
            )}
          </svg>
          {picked !== null && marked !== null && (
            <div
              className="pointer-events-none absolute -top-3 z-10 -translate-x-1/2 rounded-md border bg-popover px-2.5 py-1.5 whitespace-nowrap"
              style={{
                left: `clamp(56px, ${x(marked)}px, calc(100% - 56px))`,
              }}
            >
              <b className="font-semibold text-foreground">
                {number(data[marked].value)} {unit}
              </b>{" "}
              {label ? label(data[marked].time) : clock(data[marked].time, true)}
            </div>
          )}
        </div>
        <span />
        <div className="mt-2 flex justify-between tabular-nums">
          <span>{name(data[0].time)}</span>
          {last > 0 && <span>{name(data[last].time)}</span>}
        </div>
      </div>
    </div>
  )
}
