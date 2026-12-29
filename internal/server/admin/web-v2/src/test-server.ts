import { vi } from "vitest"

type Answer = { status?: number; body?: unknown }

/**
 * Stands in for the server in tests. Keys are "METHOD /path" without /api/v1.
 * A list answers one call after the other, and its last entry stays.
 */
export function serve(routes: Record<string, Answer | Answer[]>) {
  const calls: { route: string; body: unknown; team: string | null }[] = []
  const left = new Map(
    Object.entries(routes).map(([route, answer]) => [
      route,
      Array.isArray(answer) ? [...answer] : [answer],
    ]),
  )
  vi.stubGlobal(
    "fetch",
    vi.fn(async (url: string, init: RequestInit = {}) => {
      const route = `${init.method ?? "GET"} ${url.replace("/api/v1", "")}`
      calls.push({
        route,
        body: init.body ? JSON.parse(String(init.body)) : undefined,
        team: new Headers(init.headers).get("x-team-slug"),
      })
      const answers = left.get(route)
      if (!answers) return new Response("{}", { status: 404 })
      const { status = 200, body = {} } =
        answers.length > 1 ? answers.shift()! : answers[0]
      return new Response(status === 204 ? null : JSON.stringify(body), {
        status,
      })
    }),
  )
  return {
    calls,
    /** The bodies sent to one route. */
    sent: (route: string) =>
      calls.filter((call) => call.route === route).map((call) => call.body),
  }
}
