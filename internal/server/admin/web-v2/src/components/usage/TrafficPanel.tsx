import { useState } from "react"
import BarChart from "@/components/BarChart"
import SegmentedControl from "@/components/SegmentedControl"
import RangeControl from "@/components/usage/RangeControl"
import UsagePanel from "@/components/usage/UsagePanel"
import type { useUsage } from "@/hooks/use-usage"
import { periodLabel, type UsageRange } from "@/lib/usage"

type Measure = "requests" | "failures"

const measures = [
  { value: "requests" as const, content: "Requests" },
  { value: "failures" as const, content: "Failed" },
]

/** Requests per hour or day, on Overview. */
export default function TrafficPanel({
  usage,
  range,
  onRange,
}: {
  usage: ReturnType<typeof useUsage>
  range: UsageRange
  onRange: (range: UsageRange) => void
}) {
  const [measure, setMeasure] = useState<Measure>("requests")

  return (
    <UsagePanel
      title="Traffic"
      usage={usage}
      action={
        <div className="flex flex-wrap gap-2">
          <SegmentedControl
            ariaLabel="Measure"
            options={measures}
            value={measure}
            onChange={setMeasure}
          />
          <RangeControl value={range} onChange={onRange} />
        </div>
      }
    >
      {(report) => (
        <>
          <BarChart
            title={measure === "requests" ? "Requests" : "Failed requests"}
            unit={measure === "requests" ? "requests" : "failed"}
            data={report.rows.map((row) => ({
              label: periodLabel(row.start ?? "", range),
              value: row[measure],
            }))}
          />
          <p className="border-t px-5 py-3 text-sm text-muted-foreground">
            Portr counts requests here. Their contents stay on each developer’s
            machine. TCP tunnels only count towards data.
          </p>
        </>
      )}
    </UsagePanel>
  )
}
