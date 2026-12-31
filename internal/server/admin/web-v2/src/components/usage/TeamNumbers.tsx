import type { ReactNode } from "react"
import { Link } from "react-router-dom"
import Spark from "@/components/Spark"
import { Progress } from "@/components/ui/progress"
import { Skeleton } from "@/components/ui/skeleton"
import { useTeamPlan } from "@/hooks/use-team-plan"
import { useUsage } from "@/hooks/use-usage"
import {
  dataText,
  expectedUse,
  failureRate,
  GB,
  gigabytes,
  rangeText,
  requestChange,
  type UsageRange,
  type UsageReport,
} from "@/lib/usage"
import { cn } from "@/lib/utils"

function Requests({ report, range }: { report: UsageReport; range: UsageRange }) {
  const change = requestChange(report)
  return (
    <>
      {report.total.requests.toLocaleString()}
      {change !== null && (
        <span className="ml-2 text-sm font-normal tracking-normal text-muted-foreground">
          <span className="sr-only">
            change on the {rangeText[range].replace("the last ", "")} before:{" "}
          </span>
          {change > 0 && "+"}
          {change}%
        </span>
      )}
    </>
  )
}

type PlanData = NonNullable<
  NonNullable<ReturnType<typeof useTeamPlan>>["data"]
>

function DataNote({ data }: { data: PlanData }) {
  const limit = gigabytes(data.limit)
  const end = expectedUse(data)
  const resets = new Date(data.period_end).toLocaleDateString("en-GB", {
    day: "numeric",
    month: "short",
  })
  let text = `Of ${limit} GB`
  if (data.used >= data.limit) text = `All ${limit} GB used`
  else if (end !== null && end > data.limit) {
    text = `Of ${limit}, likely to run out before ${resets}`
  } else if (end !== null && end >= GB) {
    text = `Of ${limit}, heading for ${Math.round(end / GB)} by ${resets}`
  }
  return (
    <>
      <Progress
        value={Math.min(100, (data.used / data.limit) * 100)}
        aria-label={`${gigabytes(data.used)} of ${limit} GB used`}
        className="my-2 h-1.5 bg-muted"
      />
      {text}
    </>
  )
}

/** The numbers a team acts on, at the top of Overview. */
export default function TeamNumbers({
  team,
  range,
  members,
  byTime,
}: {
  team: string
  range: UsageRange
  members: number
  byTime: ReturnType<typeof useUsage>
}) {
  const plan = useTeamPlan(team)
  const { report: byPerson } = useUsage(team, range, "person")
  const { report } = byTime
  const alone = plan?.plan?.id === "solo"
  // People who have left still have numbers.
  const active = Math.min(
    members,
    byPerson?.rows.filter((row) => row.person?.email).length ?? 0,
  )
  const idle = members - active
  const wait = <Skeleton className="mt-1 h-8 w-24" />

  const items: {
    label: string
    value: ReactNode
    note: ReactNode
    to: string
  }[] = [
    {
      label: "Requests",
      value: report ? <Requests report={report} range={range} /> : wait,
      note: report && (
        <Spark
          data={report.rows.map((row) => row.requests)}
          label={`Requests over ${rangeText[range]}`}
        />
      ),
      to: "metrics",
    },
    {
      label: "Failed requests",
      value: report ? failureRate(report.total) : wait,
      note: report && (
        <Spark
          data={report.rows.map((row) => row.failures)}
          label={`Failed requests over ${rangeText[range]}`}
        />
      ),
      to: "metrics",
    },
    plan?.data
      ? {
          label: "Data this month",
          value: `${gigabytes(plan.data.used)} GB`,
          note: <DataNote data={plan.data} />,
          to: "metrics",
        }
      : {
          label: "Data",
          value: report ? dataText(report.total.bytes) : wait,
          note: `In and out over ${rangeText[range]}`,
          to: "metrics",
        },
  ]
  if (!alone) {
    items.push({
      label: "People using it",
      value: byPerson ? `${active} of ${members}` : wait,
      note:
        byPerson &&
        (idle > 0
          ? `${idle} ${idle === 1 ? "hasn’t" : "haven’t"} used a tunnel lately`
          : members === 1
            ? "Just you"
            : "Everyone has used a tunnel lately"),
      to: "users",
    })
  }

  return (
    <ul
      className={cn(
        "grid gap-px overflow-hidden rounded-xl border bg-border",
        alone ? "sm:grid-cols-3" : "sm:grid-cols-2 xl:grid-cols-4",
      )}
    >
      {items.map(({ label, value, note, to }) => (
        <li key={label} className="bg-card">
          <Link
            to={`/${team}/${to}`}
            className="block h-full px-5 py-4 -outline-offset-2 hover:bg-subtle"
          >
            <span className="block text-sm text-muted-foreground">{label}</span>
            <span className="mt-1 block text-3xl font-semibold tracking-[-0.03em] tabular-nums">
              {value}
            </span>
            <span className="mt-1 block text-sm text-muted-foreground">
              {note}
            </span>
          </Link>
        </li>
      ))}
    </ul>
  )
}
