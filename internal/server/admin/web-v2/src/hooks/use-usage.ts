import { useCallback, useEffect, useState } from "react"
import { errorText, request } from "@/lib/request"
import type { UsageRange, UsageReport } from "@/lib/usage"

// The server is up to 30 seconds behind itself.
const REFRESH_MS = 60_000

/** What a team's tunnels carried, kept up to date. Null while it loads. */
export function useUsage(
  team: string | undefined,
  range: UsageRange,
  group: "time" | "address" | "person",
  address = "",
) {
  const query = new URLSearchParams({
    range,
    group,
    ...(address && { address }),
  }).toString()
  const key = `${team} ${query}`
  const [loaded, setLoaded] = useState<{ key: string; report: UsageReport }>()
  const [failed, setFailed] = useState<{ key: string; text: string }>()
  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    if (!team) return
    let current = true
    const load = () =>
      request<UsageReport>(`/usage?${query}`, { team }).then(
        (report) => {
          if (!current) return
          setLoaded({ key, report })
          setFailed(undefined)
        },
        (err) => current && setFailed({ key, text: errorText(err) }),
      )
    void load()
    // A tab nobody is looking at does not ask the server.
    const timer = setInterval(() => {
      if (!document.hidden) void load()
    }, REFRESH_MS)
    return () => {
      current = false
      clearInterval(timer)
    }
  }, [team, query, key, attempt])

  const report = loaded?.key === key ? loaded.report : null
  return {
    report,
    // Numbers that are a minute old are better than an error.
    error: !report && failed?.key === key ? failed.text : "",
    retry: useCallback(() => setAttempt((count) => count + 1), []),
  }
}
