import LineChart, { type ChartPoint } from "@/components/LineChart"
import Panel from "@/components/Panel"
import { Skeleton } from "@/components/ui/skeleton"
import type { ChartData, ChartDataPoint } from "@/types"

const MB = 1024 * 1024

/** The first round number above the highest reading, so the scale holds still. */
const scale = (data: ChartPoint[], smallest: number) => {
  const top = Math.max(smallest, ...data.map((point) => point.value))
  const step = 10 ** Math.floor(Math.log10(top))
  return [1, 2, 4, 6, 8, 10].map((n) => n * step).find((n) => n >= top) ?? top
}

const toPoints = (data: ChartDataPoint[], divideBy = 1): ChartPoint[] =>
  data
    .map(({ timestamp, value }) => ({
      time: new Date(timestamp).getTime(),
      value: value / divideBy,
    }))
    .sort((a, b) => a.time - b.time)

function MetricPanel({
  title,
  description,
  data,
  unit,
  max,
  isLoading,
}: {
  title: string
  description: string
  data: ChartPoint[]
  unit: string
  max: number
  isLoading: boolean
}) {
  return (
    <Panel title={title} description={description} flush>
      {isLoading ? (
        <div className="p-5">
          <Skeleton className="h-50 w-full rounded-sm" />
        </div>
      ) : data.length === 0 ? (
        <p className="flex h-60 items-center justify-center text-sm text-muted-foreground">
          No data yet
        </p>
      ) : (
        <LineChart title={title} data={data} unit={unit} max={max} />
      )}
    </Panel>
  )
}

export function MetricsChart({
  chartData,
  isLoading,
}: {
  chartData: ChartData
  isLoading: boolean
}) {
  const cpu = toPoints(chartData.cpu_usage)
  const megabytes = toPoints(chartData.memory_usage, MB)
  const inGigabytes = megabytes.some((point) => point.value >= 1024)
  const memory = inGigabytes
    ? toPoints(chartData.memory_usage, MB * 1024)
    : megabytes

  return (
    <div className="grid gap-6 lg:grid-cols-2">
      <MetricPanel
        title="CPU usage"
        description="Percentage of available CPU in use"
        data={cpu}
        unit="%"
        max={Math.min(100, scale(cpu, 10))}
        isLoading={isLoading}
      />
      <MetricPanel
        title="Memory usage"
        description="System memory held by the server"
        data={memory}
        unit={inGigabytes ? "GB" : "MB"}
        max={scale(memory, 1)}
        isLoading={isLoading}
      />
    </div>
  )
}
