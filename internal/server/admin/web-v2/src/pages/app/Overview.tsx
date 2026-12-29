import { useState } from "react"
import { Link, useParams } from "react-router-dom"
import { ArrowRight, Copy, LoaderCircle } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import GuidedSetup from "@/components/GuidedSetup"
import Panel from "@/components/Panel"
import ConnectionAddress from "@/components/ConnectionAddress"
import { PlanAction } from "@/components/PlanNotice"
import Stats from "@/components/Stats"
import BusiestAddresses from "@/components/usage/BusiestAddresses"
import TeamNumbers from "@/components/usage/TeamNumbers"
import TrafficPanel from "@/components/usage/TrafficPanel"
import { useUsage } from "@/hooks/use-usage"
import { useSetupScript, useTeamOverview } from "@/hooks/use-team-overview"
import { useTeamPlan } from "@/hooks/use-team-plan"
import StatusDot from "@/components/StatusDot"
import { publicAddress } from "@/lib/connections"
import { relativeTime } from "@/lib/humanize"
import { planProblem } from "@/lib/paused"
import { personName } from "@/lib/people"
import { useUserStore } from "@/lib/store"
import type { UsageRange } from "@/lib/usage"
import { cn, copyCodeToClipboard } from "@/lib/utils"
import type { Connection } from "@/types"

const headline =
  "text-[clamp(1.9rem,4vw,2.75rem)] leading-[1.05] font-semibold tracking-[-0.03em]"

/** The page's headline, with its actions beside it. */
function PageHead({
  title,
  description,
  children,
}: {
  title: string
  description?: string
  children: React.ReactNode
}) {
  return (
    <div className="flex flex-wrap items-end justify-between gap-5 pt-3 pb-1">
      <div>
        <h2 className={headline}>{title}</h2>
        {description && (
          <p className="mt-3 max-w-[58ch] text-muted-foreground">
            {description}
          </p>
        )}
      </div>
      {children}
    </div>
  )
}

function DocsLink() {
  return (
    <Button asChild variant="outline">
      <a
        href="https://portr.dev/docs/client"
        target="_blank"
        rel="noopener noreferrer"
      >
        Client docs
      </a>
    </Button>
  )
}

/** A running tunnel: its address, who opened it and a button to copy it. */
function LiveTunnel({
  connection,
  baseDomain,
}: {
  connection: Connection
  baseDomain: string
}) {
  const address = publicAddress(connection, baseDomain)

  return (
    <li className="flex items-center gap-3 py-2 pr-3 pl-5">
      <StatusDot live />
      <div className="min-w-0 flex-1">
        <p className="truncate font-medium [&_span]:font-normal">
          <ConnectionAddress connection={connection} baseDomain={baseDomain} />
        </p>
        <p className="truncate text-sm text-muted-foreground">
          {personName(connection.created_by.user)},{" "}
          {relativeTime(connection.started_at ?? connection.created_at)}
        </p>
      </div>
      {address && (
        <Button
          type="button"
          variant="ghost"
          size="icon"
          aria-label={`Copy ${address}`}
          className="text-muted-foreground"
          onClick={() => copyCodeToClipboard(address, "Address copied")}
        >
          <Copy />
        </Button>
      )}
    </li>
  )
}

/** Fetches the setup command only when it is shown, so established teams'
 *  overview never pulls the credential. */
function FirstRunSetup({ team }: { team?: string }) {
  const { script, state, retry } = useSetupScript(team)

  return (
    <GuidedSetup
      team={team}
      setupState={state}
      setupScript={script}
      onRetry={retry}
    />
  )
}

export default function Overview() {
  const { team } = useParams<{ team: string }>()
  const currentUser = useUserStore((state) => state.currentUser)
  const {
    liveConnections,
    baseDomain,
    totalConnections,
    activeConnections,
    teamMembers,
    countsTraffic,
    loading,
  } = useTeamOverview(team)

  const [range, setRange] = useState<UsageRange>("7d")
  const byTime = useUsage(
    countsTraffic && totalConnections > 0 ? team : undefined,
    range,
    "time",
  )

  const teamName = currentUser?.team?.name || team
  const plan = useTeamPlan(team)
  const problem = plan && planProblem(plan, teamName ?? "")
  // The notice above the page says it when staff suspended the team. No date or
  // payment brings its tunnels back.
  const suspended = !!currentUser?.team?.suspended
  const paused = problem?.paused && !suspended ? problem : null

  // Which page this is depends on whether the team has ever connected, so hold
  // a neutral frame rather than flashing the wrong one.
  if (loading) {
    return (
      <div className="space-y-6">
        <div className="grid gap-3 sm:grid-cols-3">
          {[0, 1, 2].map((item) => (
            <Skeleton key={item} className="h-20 rounded-xl" />
          ))}
        </div>
        <Skeleton className="h-56 rounded-xl" />
      </div>
    )
  }

  // First run: the whole page is the setup path, because nothing else exists yet.
  if (totalConnections === 0 && !paused && !suspended) {
    return (
      <div className="space-y-6">
        <div className="py-4">
          <h2 className={headline}>Bring your first tunnel online</h2>
          <p className="mt-3 max-w-[52ch] text-muted-foreground">
            Install the Portr client, connect it to {teamName}, then
            turn any local service into a public address.
          </p>
        </div>

        <FirstRunSetup team={team} />

        <div className="flex items-center gap-3 rounded-xl border p-5">
          <LoaderCircle className="size-4 animate-spin text-muted-foreground motion-reduce:animate-none" />
          <p>Waiting for your first tunnel</p>
        </div>
      </div>
    )
  }

  let running = `${activeConnections} tunnels running`
  if (activeConnections === 0) running = "No tunnels running right now"
  if (activeConnections === 1) running = "1 tunnel running"

  let description = paused?.text
  if (!paused && activeConnections > 0) {
    description = "Everything your team is sharing right now."
  } else if (!paused && !suspended) {
    description =
      "Start a tunnel from the Portr client and it appears here within seconds."
  }

  const readouts = [
    { label: "Active tunnels", value: activeConnections },
    { label: "Team members", value: teamMembers },
    { label: "Connections all time", value: totalConnections },
  ]

  return (
    <div className="space-y-6">
      <PageHead
        title={paused?.title ?? running}
        description={description}
      >
        <div className="flex flex-wrap items-center gap-2">
          {paused ? (
            <PlanAction problem={paused} />
          ) : (
            <Button asChild>
              <Link to={`/${team}/connections`}>View connections</Link>
            </Button>
          )}
          <DocsLink />
        </div>
      </PageHead>

      {countsTraffic && team ? (
        <>
          <TeamNumbers
            team={team}
            range={range}
            members={teamMembers}
            byTime={byTime}
          />
          <TrafficPanel usage={byTime} range={range} onRange={setRange} />
        </>
      ) : (
        <Stats items={readouts} />
      )}

      <div className={cn("grid gap-6", countsTraffic && "lg:grid-cols-2")}>
        <Panel
          title="Live now"
          flush
          action={
            <Button
              asChild
              variant="ghost"
              size="sm"
              className="-my-1 text-muted-foreground"
            >
              <Link to={`/${team}/connections`}>
                All connections
                <ArrowRight />
              </Link>
            </Button>
          }
        >
          {liveConnections.length === 0 ? (
            <p className="px-6 py-12 text-center text-muted-foreground">
              {paused
                ? "Nothing is running."
                : "Nothing is running. Tunnels appear here within seconds."}
            </p>
          ) : (
            <ul className="divide-y">
              {liveConnections.map((connection) => (
                <LiveTunnel
                  key={connection.id}
                  connection={connection}
                  baseDomain={baseDomain}
                />
              ))}
            </ul>
          )}
        </Panel>
        {countsTraffic && team && (
          <BusiestAddresses team={team} range={range} baseDomain={baseDomain} />
        )}
      </div>

      <Panel flush>
        <Link
          to={`/${team}/connect`}
          className="flex w-full items-center justify-between gap-3 px-5 py-4 text-left transition-colors -outline-offset-2 hover:bg-subtle"
        >
          <span>
            <span className="block font-medium">
              Connect another machine
            </span>
            <span className="block text-sm text-muted-foreground">
              Install the client and sign it in to this team.
            </span>
          </span>
          <ArrowRight className="size-4 shrink-0 text-muted-foreground" />
        </Link>
      </Panel>
    </div>
  )
}
