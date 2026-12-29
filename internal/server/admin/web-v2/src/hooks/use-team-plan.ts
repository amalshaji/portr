import { useEffect, useState } from "react"
import { useUserStore } from "@/lib/store"
import { request } from "@/lib/request"

export interface TeamPlan {
  /** Null while the team has no plan. */
  plan: {
    id: string
    name: string
    max_people: number
    max_http_tunnels: number
    max_tcp_tunnels: number
    max_custom_domains: number
    max_data_gb: number
  } | null
  /** From staff rather than from a payment. */
  given: boolean
  until: string | null
  suspended: boolean
  /** Null without a plan. In bytes. */
  data: {
    used: number
    limit: number
    period_start: string
    period_end: string
  } | null
}

/** The team's plan. Null while it loads, and always on self-hosted servers. */
export function useTeamPlan(team: string | undefined) {
  const hosted = useUserStore((state) => state.authConfig?.hosted ?? false)
  const [loaded, setLoaded] = useState<{ team: string; plan: TeamPlan }>()

  useEffect(() => {
    if (!team || !hosted) return
    let current = true
    request<TeamPlan>("/team/plan", { team })
      .then((plan) => current && setLoaded({ team, plan }))
      .catch((err) => console.error("Failed to load the plan:", err))
    return () => {
      current = false
    }
  }, [team, hosted])

  return loaded && loaded.team === team ? loaded.plan : null
}
