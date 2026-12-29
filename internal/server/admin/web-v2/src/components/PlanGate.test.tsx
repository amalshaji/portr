import { afterEach, describe, expect, it, vi } from "vitest"
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router-dom"
import { openPage } from "@/lib/next"
import { openCheckout } from "@/lib/razorpay"
import { useUserStore } from "@/lib/store"
import { serve } from "@/test-server"
import type { AuthConfig, CurrentTeamUser } from "@/types"
import PlanGate from "./PlanGate"
import PlanNotice from "./PlanNotice"

vi.mock("@/lib/next", () => ({ openPage: vi.fn() }))
vi.mock("@/lib/razorpay", () => ({ openCheckout: vi.fn() }))

afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.unstubAllGlobals()
  vi.mocked(openPage).mockClear()
  useUserStore.setState({ currentUser: null, authConfig: null, teamPlan: null })
})

const none = {
  plan: null,
  given: false,
  suspended: false,
  overdue: false,
  pauses_at: null,
  data: null,
}
const state = { plan: "", next_plan: "", overdue: false }

function open(
  page: string,
  plan: object,
  { role = "owner", hosted = true, billing_enabled = true } = {},
) {
  useUserStore.setState({
    authConfig: { hosted, billing_enabled } as AuthConfig,
    currentUser: {
      role,
      user: { email: "asha@example.com" },
      team: { name: "Acme" },
    } as unknown as CurrentTeamUser,
  })
  const server = serve({
    "GET /team/plan": { body: plan },
    "GET /billing/plans": {
      body: {
        plans: [
          { id: "solo", name: "Solo", features: [], amount: 9900 },
          { id: "team", name: "Team", features: [], amount: 49900 },
        ],
      },
    },
    "GET /billing/subscription": [
      { body: state },
      { body: { ...state, plan: "team", next_plan: "team" } },
    ],
    "GET /billing/overview": { body: { usage: null, invoices: [] } },
    "POST /billing/subscribe": {
      body: { key_id: "key", subscription_id: "sub_1", starts_at: null },
    },
    "POST /billing/verify-payment": {},
  })
  render(
    <MemoryRouter initialEntries={[`/acme/${page}`]}>
      <Routes>
        <Route
          path="/:team/*"
          element={
            <>
              <PlanNotice />
              <PlanGate>the page</PlanGate>
            </>
          }
        />
      </Routes>
    </MemoryRouter>,
  )
  return server
}

describe("PlanGate", () => {
  it("lets the owner pay for a first plan", async () => {
    vi.mocked(openCheckout).mockResolvedValue({
      razorpay_subscription_id: "sub_1",
      razorpay_payment_id: "pay_1",
      razorpay_signature: "sig",
    })
    const { sent } = open("overview", none)
    expect(await screen.findByText("Choose a plan to open tunnels")).toBeTruthy()
    expect(screen.queryByText("the page")).toBeNull()
    const choose = await screen.findByRole("button", { name: "Choose Team" })
    expect(screen.getByText(/7-day refund on both plans/)).toBeTruthy()

    vi.useFakeTimers({ shouldAdvanceTime: true })
    fireEvent.click(choose)
    expect(await screen.findByText(/Waiting for Razorpay/)).toBeTruthy()
    expect(sent("POST /billing/subscribe")).toEqual([{ plan: "team" }])
    await vi.advanceTimersByTimeAsync(2000)
    await waitFor(() => expect(openPage).toHaveBeenCalledWith("/acme/overview"))
  })

  it("tells the others to ask the owner", async () => {
    open("metrics", none, { role: "admin" })
    expect(await screen.findByText(/owner needs to choose a plan/)).toBeTruthy()
  })

  it("keeps the pages open that matter without a plan", async () => {
    open("users", none)
    expect(await screen.findByText("the page")).toBeTruthy()
  })

  it("does nothing on self-hosted servers", async () => {
    const { calls } = open("overview", none, {
      hosted: false,
      billing_enabled: false,
    })
    expect(await screen.findByText("the page")).toBeTruthy()
    expect(calls).toHaveLength(0)
  })

  it("only says so where nobody can pay", async () => {
    open("overview", none, { billing_enabled: false })
    expect(await screen.findByText("This team has no plan")).toBeTruthy()
    expect(screen.getByText("the page")).toBeTruthy()
  })
})

describe("PlanNotice", () => {
  const paused = { ...none, overdue: true, pauses_at: "2026-12-27T10:00:00Z" }

  it("leads the owner to Billing when a payment paused tunnels", async () => {
    open("connections", paused)
    expect(
      (await screen.findByRole("link", { name: "Fix payment" })).getAttribute(
        "href",
      ),
    ).toBe("/acme/billing")
    expect(screen.getByText("the page")).toBeTruthy()
  })

  it("tells the others whom to ask", async () => {
    open("connections", paused, { role: "member" })
    expect(await screen.findByText("Tunnels are paused")).toBeTruthy()
    expect(screen.getByText(/Ask your team’s owner/)).toBeTruthy()
    expect(screen.queryByRole("link")).toBeNull()
  })
})
