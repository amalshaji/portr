import { gigabytes } from "@/lib/usage"
import type { TeamPlan } from "@/types"

const dayAndMonth = (value: string) =>
  new Date(value).toLocaleDateString("en-GB", { day: "numeric", month: "long" })

export interface PlanProblem {
  /** Whether tunnels are paused now. If not, they will be. */
  paused: boolean
  title: string
  text: string
  /** What the owner can do about it, on Billing. */
  action: string
}

/** What stops the team's tunnels, or will soon. Null when nothing does. */
export function planProblem(
  { plan, data, overdue, pauses_at }: TeamPlan,
  teamName: string,
): PlanProblem | null {
  if (overdue && pauses_at) {
    const day = dayAndMonth(pauses_at)
    if (!plan) {
      return {
        paused: true,
        title: "Tunnels are paused",
        text: `We couldn’t take your payment, so tunnels stopped on ${day}. Nothing has been deleted.`,
        action: "Fix payment",
      }
    }
    // Running out of data matters more than a payment that can wait.
    if (!data || data.used < data.limit) {
      return {
        paused: false,
        title: "We couldn’t take your payment",
        text: `Tunnels pause on ${day} unless it is paid.`,
        action: "Fix payment",
      }
    }
  }
  if (plan && data && data.used >= data.limit) {
    const solo = plan.id === "solo"
    return {
      paused: true,
      title: "Tunnels are paused",
      text: `${teamName} has used all ${gigabytes(data.limit)} GB of this month’s data. Tunnels start again on ${dayAndMonth(data.period_end)}${solo ? ", or as soon as you move to Team" : ""}. You won’t be charged extra.`,
      action: solo ? "Compare plans" : "See usage",
    }
  }
  return null
}
