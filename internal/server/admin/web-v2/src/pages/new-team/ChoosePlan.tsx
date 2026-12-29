import { Navigate, useParams } from "react-router-dom"
import SignedOutPage from "@/components/SignedOutPage"
import { useTeamPlanState } from "@/hooks/use-team-plan"
import { openPage } from "@/lib/next"
import PlanStep from "@/pages/billing/PlanStep"

/** The step after creating a team. */
export default function ChoosePlan() {
  const { team = "" } = useParams<{ team: string }>()
  const { plan, loaded } = useTeamPlanState(team)

  if (!loaded) return null
  if (plan?.plan) return <Navigate replace to={`/${team}/first-tunnel`} />
  // A payment that failed is sorted out on Billing.
  if (plan?.overdue) return <Navigate replace to={`/${team}/billing`} />
  return (
    <SignedOutPage title="Choose a plan" className="max-w-[820px]">
      <div className="mt-3">
        <PlanStep
          team={team}
          onPaid={() => openPage(`/${team}/first-tunnel`)}
        />
      </div>
    </SignedOutPage>
  )
}
