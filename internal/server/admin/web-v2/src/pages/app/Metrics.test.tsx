import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import { cleanup, fireEvent, render, screen } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router-dom"
import { useUserStore } from "@/lib/store"
import { serve } from "@/test-server"
import type { AuthConfig, CurrentTeamUser } from "@/types"
import Metrics from "./Metrics"
import Overview from "./Overview"

// jsdom does not have these.
Element.prototype.scrollIntoView = vi.fn()

beforeEach(() => {
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
      disconnect() {}
    },
  )
})

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  useUserStore.setState({ currentUser: null, authConfig: null })
})

const numbers = {
  requests: 200,
  status_2xx: 180,
  status_3xx: 5,
  status_4xx: 5,
  status_5xx: 6,
  failures: 10,
  bytes: 2_000_000_000,
  typical_ms: 84,
}
const none = {
  requests: 0,
  status_2xx: 0,
  status_3xx: 0,
  status_4xx: 0,
  status_5xx: 0,
  failures: 0,
  bytes: 500_000_000,
  typical_ms: null,
}
const report = (rows: unknown[]) => ({
  body: {
    total: numbers,
    before: { ...numbers, requests: 100, typical_ms: 90 },
    rows,
    row_count: rows.length,
  },
})
const byTime = report([
  { start: "2026-12-28T00:00:00+05:30", ...none },
  { start: "2026-12-29T00:00:00+05:30", ...numbers },
])
const byAddress = report([
  { address: "hooks", ...numbers },
  { address: "", ...none },
])
const byPerson = report([{ person: { id: 7, email: "asha@example.com" }, ...numbers }])

function open(
  page: "metrics" | "overview",
  {
    hosted = true,
    superuser = false,
    countsTraffic = true,
    count = 1,
    plan = "team",
  } = {},
) {
  useUserStore.setState({
    authConfig: { hosted } as AuthConfig,
    currentUser: {
      role: "owner",
      user: { is_superuser: superuser },
      team: { name: "Acme" },
    } as unknown as CurrentTeamUser,
  })
  const connections = { body: { data: [], count, base_domain: "example.test" } }
  const server = serve({
    "GET /connections/?type=active&page=1&page_size=1": connections,
    "GET /connections/?type=active&page=1&page_size=5": connections,
    "GET /connections/?type=recent&page=1&page_size=1": connections,
    "GET /config/stats": {
      body: {
        team_stats: {
          active_connections: 1,
          team_members: 2,
          counts_traffic: countsTraffic,
        },
        system_stats: { hostname: "box" },
      },
    },
    "GET /team/plan": {
      body: {
        plan: { id: plan },
        data: {
          used: 23e9,
          limit: 50e9,
          period_start: new Date().toISOString(),
          period_end: new Date().toISOString(),
        },
      },
    },
    "GET /usage?range=7d&group=time": byTime,
    "GET /usage?range=7d&group=address": byAddress,
    "GET /usage?range=7d&group=person": byPerson,
    "GET /usage?range=7d&group=time&address=hooks": byTime,
    "GET /usage?range=24h&group=time": byTime,
    "GET /usage?range=24h&group=address": byAddress,
    "GET /usage?range=24h&group=person": byPerson,
  })
  render(
    <MemoryRouter initialEntries={[`/acme/${page}`]}>
      <Routes>
        <Route path="/:team/metrics" element={<Metrics />} />
        <Route path="/:team/overview" element={<Overview />} />
      </Routes>
    </MemoryRouter>,
  )
  return server
}

const text = (content: string) => (_: string, element: Element | null) =>
  element?.textContent === content && element.tagName === "TD"

describe("Metrics", () => {
  it("shows a team's traffic, and no server numbers to its owner", async () => {
    open("metrics")
    expect(await screen.findByText("Up 100%")).toBeTruthy()
    expect(screen.getByText("5.0%", { selector: "dd" })).toBeTruthy()
    expect(screen.getByText("23 of 50 GB this month")).toBeTruthy()
    expect(await screen.findByText(text("hooks.example.test"))).toBeTruthy()
    expect(screen.getByText("TCP tunnels")).toBeTruthy()
    // 200 requests, of which 196 got an answer.
    expect(screen.getByText("No answer")).toBeTruthy()
    expect(screen.queryByText("Server")).toBeNull()
  })

  it("filters by address and breaks down by person", async () => {
    const { calls } = open("metrics")
    await screen.findByText("TCP tunnels")
    fireEvent.keyDown(screen.getByRole("combobox", { name: "Address" }), {
      key: "Enter",
    })
    fireEvent.click(await screen.findByRole("option", { name: "hooks" }))
    await screen.findByText("Up 100%")
    expect(
      calls.some((call) => call.route.endsWith("group=time&address=hooks")),
    ).toBe(true)
    fireEvent.click(screen.getByRole("radio", { name: "By person" }))
    expect(await screen.findByText("asha@example.com")).toBeTruthy()
  })

  it("shows the server's numbers to staff and on self-hosted servers", async () => {
    open("metrics", { superuser: true })
    expect(await screen.findByText(/Only Portr staff/)).toBeTruthy()
    cleanup()
    open("metrics", { hosted: false })
    expect(await screen.findByText("box")).toBeTruthy()
    expect(screen.queryByText(/Only Portr staff/)).toBeNull()
  })

  it("keeps the plain numbers when the server cannot count traffic", async () => {
    const { calls } = open("metrics", { hosted: false, countsTraffic: false })
    expect(await screen.findByText("Active tunnels")).toBeTruthy()
    expect(screen.getByText(/PORTR_TRANSPORT=websocket/)).toBeTruthy()
    expect(calls.some((call) => call.route.includes("/usage"))).toBe(false)
  })

  it("helps a team without any tunnels yet", async () => {
    open("metrics", { count: 0 })
    const link = await screen.findByRole("link", { name: "Set up the client" })
    expect(link.getAttribute("href")).toBe("/acme/connect")
  })
})

describe("Overview with traffic", () => {
  it("shows the four numbers, and three on Solo", async () => {
    open("overview")
    expect(await screen.findByText("1 of 2")).toBeTruthy()
    expect(screen.getByText("1 hasn’t used a tunnel lately")).toBeTruthy()
    expect(await screen.findByText("23 GB")).toBeTruthy()
    fireEvent.click(screen.getByRole("radio", { name: "24 hours" }))
    expect(
      await screen.findByRole("img", {
        name: "Requests over the last 24 hours",
      }),
    ).toBeTruthy()
    cleanup()
    open("overview", { plan: "solo" })
    await screen.findByText("23 GB")
    expect(screen.queryByText("People using it")).toBeNull()
  })

  it("keeps the plain numbers when the server cannot count traffic", async () => {
    open("overview", { countsTraffic: false })
    expect(await screen.findByText("Connections all time")).toBeTruthy()
    expect(screen.queryByText("Busiest addresses")).toBeNull()
  })
})
