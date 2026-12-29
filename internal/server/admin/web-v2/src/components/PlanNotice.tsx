import { CircleAlert } from "lucide-react"
import { Link, useLocation, useParams } from "react-router-dom"
import Notice from "@/components/Notice"
import { Button } from "@/components/ui/button"
import { useTeamPlan } from "@/hooks/use-team-plan"
import { planProblem, type PlanProblem } from "@/lib/paused"
import { useUserStore } from "@/lib/store"

/** The way out for the owner. The others can only ask. */
export function PlanAction({ problem }: { problem: PlanProblem }) {
  const { team } = useParams<{ team: string }>()
  const canPay = useUserStore(
    ({ authConfig, currentUser }) =>
      !!authConfig?.billing_enabled && currentUser?.role === "owner",
  )
  const isOwner = useUserStore((state) => state.currentUser?.role === "owner")

  if (canPay) {
    return (
      <Button asChild>
        <Link to={`/${team}/billing`}>{problem.action}</Link>
      </Button>
    )
  }
  if (isOwner) return null
  return <p className="text-sm">Ask your team’s owner to sort this out.</p>
}

/** Says on every page why tunnels are paused, or will be. */
export default function PlanNotice() {
  const { team = "" } = useParams<{ team: string }>()
  const page = useLocation().pathname.split("/")[2]
  const config = useUserStore((state) => state.authConfig)
  const teamName = useUserStore((state) => state.currentUser?.team?.name)
  const plan = useTeamPlan(team)
  if (!plan) return null

  const problem = planProblem(plan, teamName ?? team)
  if (!problem) {
    // Where people can pay, they get the plans to choose from instead.
    if (plan.plan || config?.billing_enabled) return null
    return (
      <Notice urgent icon={<CircleAlert />} title="This team has no plan">
        Its tunnels can’t start until it has one.
      </Notice>
    )
  }
  // Billing has more to say about it, and Overview says it in its headline.
  if (page === "billing" || (problem.paused && page === "overview")) return null
  return (
    <Notice
      urgent
      icon={<CircleAlert />}
      title={problem.title}
      action={<PlanAction problem={problem} />}
    >
      {problem.text}
    </Notice>
  )
}
