import { useState } from "react"
import { scaleFor } from "@/lib/usage"

interface BarChartProps {
  title: string
  /** At least one bar, oldest first. */
  data: { label: string; value: number }[]
  unit: string
  /** The scale never ends below this. */
  smallest?: number
  /** Whether the scale names the unit too. */
  unitOnScale?: boolean
}

const text = (value: number) => (+value.toFixed(2)).toLocaleString()

/** One bar per hour or day. Pointing at one shows the exact value. */
export default function BarChart({
  title,
  data,
  unit,
  smallest = 1,
  unitOnScale = false,
}: BarChartProps) {
  const [picked, setPicked] = useState<number | null>(null)
  const max = scaleFor(
    data.map((bar) => bar.value),
    smallest,
  )
  const shown = picked === null ? undefined : data[picked]

  return (
    <div className="p-5">
      <table className="sr-only">
        <caption>{title}</caption>
        <tbody>
          {data.map((bar, index) => (
            <tr key={index}>
              <th scope="row">{bar.label}</th>
              <td>
                {text(bar.value)} {unit}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      <div
        aria-hidden="true"
        className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 text-xs"
        onPointerLeave={() => setPicked(null)}
      >
        <div className="flex h-44 flex-col justify-between text-right text-muted-foreground tabular-nums">
          <span className="-mt-2">
            {text(max)}
            {unitOnScale && ` ${unit}`}
          </span>
          <span>{text(max / 2)}</span>
          <span className="-mb-2">0</span>
        </div>
        <div className="relative h-44 border-b">
          <span className="absolute inset-x-0 top-0 border-t" />
          <span className="absolute inset-x-0 top-1/2 border-t" />
          <div className="absolute inset-0 flex">
            {data.map((bar, index) => (
              <div
                key={index}
                className="flex h-full flex-1 items-end justify-center px-px"
                onPointerEnter={() => setPicked(index)}
                onPointerDown={() => setPicked(index)}
              >
                <span
                  className="w-full max-w-6 rounded-t-[4px] bg-foreground"
                  style={{
                    height: `${(bar.value / max) * 100}%`,
                    opacity: picked === null || picked === index ? 1 : 0.35,
                  }}
                />
              </div>
            ))}
          </div>
          {picked !== null && shown && (
            <div
              className="pointer-events-none absolute -top-3 z-10 -translate-x-1/2 rounded-md border bg-popover px-2.5 py-1.5 whitespace-nowrap"
              style={{
                left: `clamp(48px, ${((picked + 0.5) / data.length) * 100}%, calc(100% - 48px))`,
              }}
            >
              <b className="font-semibold">
                {text(shown.value)} {unit}
              </b>{" "}
              <span className="text-muted-foreground">{shown.label}</span>
            </div>
          )}
        </div>
        <span />
        <div className="mt-2 flex justify-between text-muted-foreground">
          <span>{data[0].label}</span>
          <span>{data[data.length - 1].label}</span>
        </div>
      </div>
    </div>
  )
}
