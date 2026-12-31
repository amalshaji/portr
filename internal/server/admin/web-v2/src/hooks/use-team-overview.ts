import { useCallback, useEffect, useState } from "react"
import type { Connection } from "@/types"

export type SetupState = "loading" | "ready" | "error"

/** The one-off command that authenticates a machine against this team. */
export function useSetupScript(team?: string) {
  const [script, setScript] = useState("")
  const [state, setState] = useState<SetupState>("loading")
  const [attempt, setAttempt] = useState(0)

  const retry = useCallback(() => setAttempt((count) => count + 1), [])

  useEffect(() => {
    if (!team) {
      setState("error")
      return
    }

    const controller = new AbortController()
    setState("loading")

    const load = async () => {
      try {
        const res = await fetch("/api/v1/config/setup-script", {
          headers: { "x-team-slug": team },
          signal: controller.signal,
        })
        if (!res.ok) throw new Error("setup command request failed")

        const data: unknown = await res.json()
        const command =
          typeof data === "object" &&
          data !== null &&
          "message" in data &&
          typeof data.message === "string"
            ? data.message.trim()
            : ""
        if (!command) throw new Error("setup command was empty")

        setScript(command)
        setState("ready")
      } catch {
        if (controller.signal.aborted) return
        setScript("")
        setState("error")
      }
    }

    void load()
    return () => controller.abort()
  }, [team, attempt])

  return { script, state, retry }
}

interface TeamOverview {
  /** The newest running tunnels, not all of them. */
  liveConnections: Connection[]
  baseDomain: string
  totalConnections: number
  activeConnections: number
  teamMembers: number
  /** Whether the server can count requests and data. */
  countsTraffic: boolean
  loading: boolean
}

const EMPTY: TeamOverview = {
  liveConnections: [],
  baseDomain: "",
  totalConnections: 0,
  activeConnections: 0,
  teamMembers: 0,
  countsTraffic: false,
  loading: true,
}

const REFRESH_MS = 5000

/** What the team is running plus the headline counts, kept up to date. */
export function useTeamOverview(team?: string, liveLimit = 5) {
  const [overview, setOverview] = useState<TeamOverview>(EMPTY)

  useEffect(() => {
    if (!team) return

    const controller = new AbortController()
    let timer: ReturnType<typeof setTimeout>
    setOverview(EMPTY)

    const get = async (path: string) => {
      const res = await fetch(path, {
        headers: { "x-team-slug": team },
        signal: controller.signal,
      })
      if (!res.ok) throw new Error(`${path} answered ${res.status}`)
      return res.json()
    }

    const load = async () => {
      try {
        const [live, all, stats] = await Promise.all([
          get(`/api/v1/connections/?type=active&page=1&page_size=${liveLimit}`),
          get("/api/v1/connections/?type=recent&page=1&page_size=1"),
          get("/api/v1/config/stats"),
        ])

        setOverview({
          liveConnections: live.data ?? [],
          baseDomain: live.base_domain ?? "",
          totalConnections: all.count ?? 0,
          activeConnections: stats.team_stats?.active_connections ?? 0,
          teamMembers: stats.team_stats?.team_members ?? 0,
          countsTraffic: stats.team_stats?.counts_traffic ?? false,
          loading: false,
        })
      } catch (error) {
        if (controller.signal.aborted) return
        console.error("Failed to load overview:", error)
        // Keep what is on screen. The next refresh may work.
        setOverview((current) => ({ ...current, loading: false }))
      }
      if (!controller.signal.aborted) timer = setTimeout(refresh, REFRESH_MS)
    }

    // A tab nobody is looking at waits instead of asking the server.
    const refresh = () => {
      if (document.hidden) timer = setTimeout(refresh, REFRESH_MS)
      else void load()
    }

    void load()
    return () => {
      controller.abort()
      clearTimeout(timer)
    }
  }, [team, liveLimit])

  return overview
}
