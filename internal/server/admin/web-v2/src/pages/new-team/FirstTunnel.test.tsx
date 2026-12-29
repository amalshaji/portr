import { afterEach, describe, expect, it, vi } from "vitest"
import { act, cleanup, render, screen } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router-dom"
import { useUserStore } from "@/lib/store"
import { serve } from "@/test-server"
import type { AuthConfig, CurrentTeamUser } from "@/types"
import ChoosePlan from "./ChoosePlan"
import FirstTunnel from "./FirstTunnel"

afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.unstubAllGlobals()
  useUserStore.setState({ currentUser: null, authConfig: null, teamPlan: null })
})

function open(page: string, plan: object | null) {
  useUserStore.setState({
    authConfig: { hosted: true, billing_enabled: true } as AuthConfig,
    currentUser: {
      role: "member",
      user: { email: "asha@example.com" },
      team: { name: "Acme" },
    } as unknown as CurrentTeamUser,
  })
  serve({
    "GET /team/plan": { body: { plan, overdue: false } },
    "GET /connections/?type=active&page=1&page_size=1": [
      { body: { data: [], base_domain: "example.test" } },
      {
        body: {
          data: [
            { id: 1, type: "http", subdomain: "bold-otter", status: "active" },
          ],
          base_domain: "example.test",
        },
      },
    ],
    "GET /connections/?type=recent&page=1&page_size=1": { body: { count: 0 } },
    "GET /config/stats": { body: {} },
  })
  render(
    <MemoryRouter initialEntries={[`/acme/${page}`]}>
      <Routes>
        <Route path="/:team/choose-plan" element={<ChoosePlan />} />
        <Route path="/:team/first-tunnel" element={<FirstTunnel />} />
      </Routes>
    </MemoryRouter>,
  )
}

describe("FirstTunnel", () => {
  it("notices the first tunnel by itself", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    open("choose-plan", { id: "team" })
    expect(await screen.findByText("Waiting for your tunnel")).toBeTruthy()
    expect(screen.getByRole("link", { name: "Skip for now" })).toBeTruthy()
    await act(() => vi.advanceTimersByTimeAsync(5000))
    expect(await screen.findByText("bold-otter.example.test is live")).toBeTruthy()
    expect(
      screen.getByRole("link", { name: "Go to dashboard" }).getAttribute("href"),
    ).toBe("/acme/overview")
  })

  it("asks for a plan first", async () => {
    open("first-tunnel", null)
    expect(
      await screen.findByRole("heading", { name: "Choose a plan" }),
    ).toBeTruthy()
  })
})
