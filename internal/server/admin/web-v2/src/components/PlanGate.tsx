import { useEffect, type ReactNode } from "react"
import { useLocation, useParams } from "react-router-dom"
import { Skeleton } from "@/components/ui/skeleton"
import { refreshTeamPlan, useTeamPlanState } from "@/hooks/use-team-plan"
import { useAuthConfig } from "@/lib/auth-config"
import { openPage } from "@/lib/next"
import PlanStep from "@/pages/billing/PlanStep"

/** Pages that matter without a plan, such as Users to get down to one person. */
const alwaysOpen = ["billing", "general", "my-account", "teams", "users"]

/** Shows the plans to choose from in place of the pages, until there is one. */
export default function PlanGate({ children }: { children: ReactNode }) {
  const { team = "" } = useParams<{ team: string }>()
  const page = useLocation().pathname.split("/")[2] ?? ""
  const { config, failed } = useAuthConfig()
  const { plan, loaded } = useTeamPlanState(team)
  const hosted = config?.hosted ?? false

  useEffect(() => {
    // Data runs out and payments fail while the dashboard is open.
    if (hosted && team) void refreshTeamPlan(team)
  }, [hosted, team, page])

  if (alwaysOpen.includes(page) || failed) return children
  if (!config) return null
  if (!config.hosted || !config.billing_enabled) return children
  if (!loaded) return <Skeleton className="h-96 w-full rounded-xl" />
  if (!plan || plan.plan || plan.overdue || plan.suspended) return children

  return (
    <>
      <h2 className="text-[clamp(1.9rem,4vw,2.75rem)] leading-[1.05] font-semibold tracking-[-0.03em]">
        Choose a plan to open tunnels
      </h2>
      <PlanStep team={team} onPaid={() => openPage(`/${team}/overview`)} />
    </>
  )
}
