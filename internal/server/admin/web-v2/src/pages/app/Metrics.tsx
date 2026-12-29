import { useState } from "react"
import { Link, useParams } from "react-router-dom"
import BarChart from "@/components/BarChart"
import LineChart from "@/components/LineChart"
import SegmentedControl from "@/components/SegmentedControl"
import ServerMetrics from "@/components/ServerMetrics"
import Stats from "@/components/Stats"
import RangeControl from "@/components/usage/RangeControl"
import UsageAddress from "@/components/usage/UsageAddress"
import UsagePanel from "@/components/usage/UsagePanel"
import { Button } from "@/components/ui/button"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Skeleton } from "@/components/ui/skeleton"
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table"
import { useTeamOverview } from "@/hooks/use-team-overview"
import { useTeamPlan } from "@/hooks/use-team-plan"
import { useUsage } from "@/hooks/use-usage"
import { useUserStore } from "@/lib/store"
import {
  byteUnit,
  dataText,
  failsOften,
  failureRate,
  gigabytes,
  periodLabel,
  rangeText,
  requestChange,
  scaleFor,
  type UsageNumbers,
  type UsageRange,
  type UsageReport,
} from "@/lib/usage"
import { cn } from "@/lib/utils"

// Radix selects cannot have an empty value.
const ALL = "all"

function Totals({
  report,
  dataNote,
}: {
  report: UsageReport | null
  dataNote: string
}) {
  const change = report && requestChange(report)
  const total = report?.total
  const items = [
    {
      label: "Requests",
      value: total?.requests.toLocaleString(),
      note:
        change === null
          ? "None in the time before"
          : change === 0
            ? "Same as before"
            : `${change >= 0 ? "Up" : "Down"} ${Math.abs(change)}%`,
    },
    {
      label: "Failed",
      value: total && failureRate(total),
      note: `${total?.failures.toLocaleString()} ${total?.failures === 1 ? "request" : "requests"}`,
    },
    {
      label: "Typical response",
      value: total && (total.typical_ms === null ? "None" : `${total.typical_ms} ms`),
      note:
        report?.before.typical_ms == null
          ? "So far"
          : `${report.before.typical_ms} ms before`,
    },
    {
      label: "Data",
      value: total && dataText(total.bytes),
      note: dataNote,
    },
  ]

  return (
    <dl className="grid grid-cols-2 gap-px overflow-hidden rounded-xl border bg-border lg:grid-cols-4">
      {items.map(({ label, value, note }) => (
        <div key={label} className="bg-card px-5 py-4">
          <dt className="text-sm text-muted-foreground">{label}</dt>
          <dd className="mt-1 text-3xl font-semibold tracking-[-0.03em] tabular-nums max-sm:text-2xl">
            {value ?? <Skeleton className="h-9 w-24" />}
          </dd>
          <dd className="mt-1 text-sm text-muted-foreground">
            {report ? note : <Skeleton className="h-5 w-20" />}
          </dd>
        </div>
      ))}
    </dl>
  )
}

function Charts({
  usage,
  range,
}: {
  usage: ReturnType<typeof useUsage>
  range: UsageRange
}) {
  const series = (
    report: UsageReport,
    value: (row: UsageNumbers) => number,
  ) =>
    report.rows.map((row) => ({
      label: periodLabel(row.start ?? "", range),
      value: value(row),
    }))

  return (
    <div className="grid gap-6 lg:grid-cols-2">
      <UsagePanel title="Requests" usage={usage}>
        {(report) => (
          <BarChart
            title="Requests"
            unit="requests"
            data={series(report, (row) => row.requests)}
          />
        )}
      </UsagePanel>
      <UsagePanel title="Failed requests" usage={usage}>
        {(report) => (
          <BarChart
            title="Failed requests"
            unit="failed"
            data={series(report, (row) => row.failures)}
          />
        )}
      </UsagePanel>
      <UsagePanel title="Response time" usage={usage}>
        {(report) => {
          const measured = report.rows.filter((row) => row.typical_ms !== null)
          if (measured.length === 0) {
            return (
              <p className="flex h-60 items-center justify-center text-sm text-muted-foreground">
                No responses in this period
              </p>
            )
          }
          const labels = new Map(
            measured.map((row) => [
              Date.parse(row.start ?? ""),
              periodLabel(row.start ?? "", range),
            ]),
          )
          const data = measured.map((row) => ({
            time: Date.parse(row.start ?? ""),
            value: row.typical_ms ?? 0,
          }))
          return (
            <LineChart
              title="Response time"
              unit="ms"
              max={scaleFor(
                data.map((point) => point.value),
                50,
              )}
              data={data}
              label={(time) => labels.get(time) ?? ""}
            />
          )
        }}
      </UsagePanel>
      <UsagePanel title="Data" usage={usage}>
        {(report) => {
          const unit = byteUnit(Math.max(...report.rows.map((row) => row.bytes)))
          return (
            <BarChart
              title="Data"
              unit={unit.name}
              unitOnScale
              data={series(report, (row) => row.bytes / unit.size)}
            />
          )
        }}
      </UsagePanel>
    </div>
  )
}

function Responses({ usage }: { usage: ReturnType<typeof useUsage> }) {
  return (
    <UsagePanel title="Responses" usage={usage}>
      {({ total }) => {
        const answered =
          total.status_2xx +
          total.status_3xx +
          total.status_4xx +
          total.status_5xx
        const rows = [
          { code: "2xx", meaning: "Worked", count: total.status_2xx },
          { code: "3xx", meaning: "Sent elsewhere", count: total.status_3xx },
          {
            code: "4xx",
            meaning: "Refused or not found",
            count: total.status_4xx,
          },
          { code: "5xx", meaning: "Your app failed", count: total.status_5xx },
        ]
        if (total.requests > answered) {
          rows.push({
            code: "None",
            meaning: "No answer",
            count: total.requests - answered,
          })
        }
        return (
          <ul className="divide-y">
            {rows.map(({ code, meaning, count }) => (
              <li
                key={code}
                className="grid grid-cols-[44px_minmax(0,1fr)_auto] items-center gap-x-3 px-5 py-3 text-sm sm:grid-cols-[44px_170px_minmax(0,1fr)_72px]"
              >
                <span className="font-mono text-[13px]">{code}</span>
                <span className="text-muted-foreground">{meaning}</span>
                <span
                  aria-hidden="true"
                  className="h-2 max-sm:order-last max-sm:col-span-3 max-sm:mt-2"
                >
                  <span
                    className="block h-full min-w-0.5 rounded-r-[4px] bg-foreground"
                    style={{
                      width: `${(count / (total.requests || 1)) * 100}%`,
                    }}
                  />
                </span>
                <span className="text-right font-medium tabular-nums">
                  {count.toLocaleString()}
                </span>
              </li>
            ))}
          </ul>
        )
      }}
    </UsagePanel>
  )
}

type BreakdownBy = "address" | "person"

const breakdowns = [
  { value: "address" as const, content: "By address" },
  { value: "person" as const, content: "By person" },
]

function Breakdown({
  team,
  range,
  baseDomain,
}: {
  team: string
  range: UsageRange
  baseDomain: string
}) {
  const [by, setBy] = useState<BreakdownBy>("address")
  const usage = useUsage(team, range, by)

  return (
    <UsagePanel
      title="Breakdown"
      usage={usage}
      action={
        <SegmentedControl
          ariaLabel="Break down by"
          options={breakdowns}
          value={by}
          onChange={setBy}
        />
      }
    >
      {(report) =>
        report.rows.length === 0 ? (
          <p className="px-6 py-12 text-center text-muted-foreground">
            No traffic in this period.
          </p>
        ) : (
          <>
            <Table>
              <TableHeader>
                <TableRow className="hover:bg-transparent">
                  <TableHead>{by === "address" ? "Address" : "Person"}</TableHead>
                  <TableHead className="text-right">Requests</TableHead>
                  <TableHead className="text-right">Failed</TableHead>
                  {by === "address" && (
                    <TableHead className="hidden text-right sm:table-cell">
                      Response
                    </TableHead>
                  )}
                  <TableHead className="text-right">Data</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {report.rows.map((row) => {
                  const tcp = by === "address" ? !row.address : !row.requests
                  return (
                    <TableRow key={row.person?.id ?? row.address}>
                      <TableCell className="h-12 w-full max-w-0 truncate font-medium">
                        {by === "address" ? (
                          <UsageAddress
                            address={row.address ?? ""}
                            baseDomain={baseDomain}
                            suffixClass="max-sm:hidden"
                          />
                        ) : (
                          row.person?.email || "Someone who left"
                        )}
                      </TableCell>
                      <TableCell className="text-right tabular-nums">
                        {tcp ? (
                          <span className="text-muted-foreground">TCP</span>
                        ) : (
                          row.requests.toLocaleString()
                        )}
                      </TableCell>
                      <TableCell
                        className={cn(
                          "text-right tabular-nums",
                          failsOften(row)
                            ? "font-medium text-destructive"
                            : "text-muted-foreground",
                        )}
                      >
                        {!tcp && failureRate(row)}
                      </TableCell>
                      {by === "address" && (
                        <TableCell className="hidden text-right text-muted-foreground tabular-nums sm:table-cell">
                          {row.typical_ms !== null && `${row.typical_ms} ms`}
                        </TableCell>
                      )}
                      <TableCell className="text-right tabular-nums">
                        {dataText(row.bytes)}
                      </TableCell>
                    </TableRow>
                  )
                })}
              </TableBody>
            </Table>
            {report.row_count > report.rows.length && (
              <p className="border-t px-5 py-3 text-sm text-muted-foreground">
                The busiest {report.rows.length} of {report.row_count}.
              </p>
            )}
          </>
        )
      }
    </UsagePanel>
  )
}

function TrafficMetrics({
  team,
  baseDomain,
}: {
  team: string
  baseDomain: string
}) {
  const [range, setRange] = useState<UsageRange>("7d")
  const [address, setAddress] = useState("")
  const usage = useUsage(team, range, "time", address)
  const { report: addresses } = useUsage(team, range, "address")
  const data = useTeamPlan(team)?.data

  // The chosen one stays in the list when the new period has nothing for it.
  const names = new Set(
    addresses?.rows.flatMap((row) => row.address || []).concat(address || []),
  )

  return (
    <>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <Select
          value={address || ALL}
          onValueChange={(next) => setAddress(next === ALL ? "" : next)}
        >
          <SelectTrigger aria-label="Address" className="w-56">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={ALL}>All addresses</SelectItem>
            {[...names].map((name) => (
              <SelectItem key={name} value={name}>
                {name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <RangeControl value={range} onChange={setRange} />
      </div>
      <Totals
        report={usage.report}
        dataNote={
          data
            ? `${gigabytes(data.used)} of ${gigabytes(data.limit)} GB this month`
            : `In and out over ${rangeText[range]}`
        }
      />
      <Charts usage={usage} range={range} />
      <Responses usage={usage} />
      <Breakdown team={team} range={range} baseDomain={baseDomain} />
    </>
  )
}

export default function Metrics() {
  const { team = "" } = useParams<{ team: string }>()
  const {
    loading,
    totalConnections,
    activeConnections,
    teamMembers,
    countsTraffic,
    baseDomain,
  } = useTeamOverview(team, 1)
  const authConfig = useUserStore((state) => state.authConfig)
  const isSuperuser = useUserStore(
    (state) => state.currentUser?.user.is_superuser ?? false,
  )
  const seesServer = isSuperuser || authConfig?.hosted === false

  return (
    <div className="space-y-6">
      {loading ? (
        <Skeleton className="h-56 rounded-xl" />
      ) : !countsTraffic ? (
        <>
          <Stats
            items={[
              { label: "Active tunnels", value: activeConnections },
              { label: "Team members", value: teamMembers },
              { label: "Connections all time", value: totalConnections },
            ]}
          />
          <p className="text-sm text-muted-foreground">
            Requests, failures and data are counted when the server runs with
            PORTR_TRANSPORT=websocket.
          </p>
        </>
      ) : totalConnections === 0 ? (
        <section className="rounded-xl border px-6 py-14 sm:px-10">
          <h2 className="text-2xl font-semibold tracking-[-0.03em]">
            Your numbers start with your first tunnel
          </h2>
          <p className="mt-2 max-w-[56ch] text-muted-foreground">
            Once one is running you’ll see requests, failures, response times
            and data here, for each address and each person.
          </p>
          <Button className="mt-6" asChild>
            <Link to={`/${team}/connect`}>Set up the client</Link>
          </Button>
        </section>
      ) : (
        <TrafficMetrics team={team} baseDomain={baseDomain} />
      )}
      {seesServer && <ServerMetrics team={team} />}
    </div>
  )
}
