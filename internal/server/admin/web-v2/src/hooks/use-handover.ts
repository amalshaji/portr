import { useCallback, useEffect, useState } from "react"
import { useUserStore } from "@/lib/store"
import { request } from "@/lib/request"

/** The owner asked a member to take over the team. */
export interface Handover {
  member_id: number
  email: string
  expires_at: string
  for_me: boolean
  /** Whether that member has to approve their own payments first. */
  needs_payment: boolean
}

/** The team's open request, if this person may see it. Hosted servers only. */
export function useHandover(team: string | undefined) {
  const hosted = useUserStore((state) => state.authConfig?.hosted ?? false)
  const [loaded, setLoaded] = useState<{
    team: string
    handover: Handover | null
  }>()

  const load = useCallback(async () => {
    if (!team || !hosted) return
    try {
      const { request: handover } = await request<{
        request: Handover | null
      }>("/team/handover", { team })
      setLoaded({ team, handover })
    } catch (error) {
      console.error("Failed to load the handover request:", error)
    }
  }, [team, hosted])

  useEffect(() => {
    void load()
  }, [load])

  return {
    handover: loaded?.team === team ? (loaded?.handover ?? null) : null,
    load,
  }
}
