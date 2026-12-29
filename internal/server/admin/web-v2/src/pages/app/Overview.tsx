import { Link, useParams } from "react-router-dom"
import { ArrowRight, ExternalLink } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import GuidedSetup from "@/components/GuidedSetup"
import Panel from "@/components/Panel"
import RouteLine, {
  connectionRouteName,
  connectionRouteState,
} from "@/components/RouteLine"
import Stats from "@/components/Stats"
import { useSetupScript, useTeamOverview } from "@/hooks/use-team-overview"
import { relativeTime } from "@/lib/humanize"

/** The page's headline in both states, with its actions beside it. */
function PageHead({
  title,
  description,
  children,
}: {
  title: string
  description: string
  children?: React.ReactNode
}) {
  return (
    <div className="flex flex-wrap items-end justify-between gap-5 pt-3 pb-1">
      <div>
        <h2 className="text-[clamp(1.9rem,4vw,2.75rem)] leading-[1.05] font-semibold tracking-[-0.03em]">
          {title}
        </h2>
        <p className="mt-3 max-w-[58ch] text-muted-foreground">{description}</p>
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
        <ExternalLink className="size-3.5" />
      </a>
    </Button>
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
  const {
    connections,
    totalConnections,
    activeConnections,
    teamMembers,
    loading,
  } = useTeamOverview(team)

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
  if (totalConnections === 0) {
    return (
      <div className="space-y-6">
        <PageHead
          title="Bring your first tunnel online"
          description="Install the Portr client, connect it to this workspace, then turn any local service into a shareable endpoint."
        >
          <DocsLink />
        </PageHead>

        <FirstRunSetup team={team} />
      </div>
    )
  }

  const readouts = [
    { label: "Active tunnels", value: activeConnections },
    { label: "Team members", value: teamMembers },
    { label: "Connections all time", value: totalConnections },
  ]

  return (
    <div className="space-y-6">
      <PageHead
        title={
          activeConnections === 0
            ? "No tunnels running right now"
            : activeConnections === 1
              ? "1 tunnel running"
              : `${activeConnections} tunnels running`
        }
        description={
          activeConnections === 0
            ? "Start a tunnel from the Portr client and it appears here within seconds."
            : "Live routes are serving traffic through this workspace right now."
        }
      >
        <div className="flex flex-wrap gap-2">
          <Button asChild>
            <Link to={`/${team}/connections`}>View connections</Link>
          </Button>
          <DocsLink />
        </div>
      </PageHead>

      <Stats items={readouts} />

      <Panel
        title="Recent routes"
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
              <ArrowRight className="size-3.5" />
            </Link>
          </Button>
        }
      >
        {connections.length === 0 ? (
          <p className="px-4 py-8 text-center text-sm text-muted-foreground">
            No connections yet. Start a tunnel to see it here.
          </p>
        ) : (
          <ul className="divide-y divide-border">
            {connections.map((connection) => (
              <li
                key={connection.id}
                className="flex items-center gap-4 px-5 py-3.5"
              >
                <RouteLine
                  name={connectionRouteName(connection)}
                  state={connectionRouteState(connection)}
                  className="flex-1"
                />
                <span className="w-20 shrink-0 text-right text-sm text-muted-foreground">
                  {relativeTime(connection.started_at ?? connection.created_at)}
                </span>
              </li>
            ))}
          </ul>
        )}
      </Panel>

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
              Install the client and authenticate it against this team.
            </span>
          </span>
          <ArrowRight className="size-4 shrink-0 text-muted-foreground" />
        </Link>
      </Panel>
    </div>
  )
}
