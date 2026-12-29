import { useEffect } from "react"
import { request } from "@/lib/request"
import { useUserStore } from "@/lib/store"
import type { TeamPlan } from "@/types"

const loading = new Map<string, Promise<void>>()

/** Loads the plan again, for every part of the page that shows it. */
export function refreshTeamPlan(team: string) {
  const current = loading.get(team)
  if (current) return current
  const load = request<TeamPlan>("/team/plan", { team })
    .then((plan) => useUserStore.setState({ teamPlan: { team, plan } }))
    .catch((err) => {
      console.error("Failed to load the plan:", err)
      // What is known already is more use than nothing.
      if (useUserStore.getState().teamPlan?.team !== team) {
        useUserStore.setState({ teamPlan: { team, plan: null } })
      }
    })
    .finally(() => loading.delete(team))
  loading.set(team, load)
  return load
}

/**
 * The team's plan. `loaded` is also true when it could not be found out. On
 * self-hosted servers it never loads.
 */
export function useTeamPlanState(team: string | undefined) {
  const hosted = useUserStore((state) => state.authConfig?.hosted ?? false)
  const known = useUserStore((state) => state.teamPlan)

  useEffect(() => {
    if (team && hosted) void refreshTeamPlan(team)
  }, [team, hosted])

  const current = hosted && known?.team === team ? known : null
  return { plan: current?.plan ?? null, loaded: current !== null }
}

/** The team's plan. Null while it loads, and always on self-hosted servers. */
export const useTeamPlan = (team: string | undefined) =>
  useTeamPlanState(team).plan
