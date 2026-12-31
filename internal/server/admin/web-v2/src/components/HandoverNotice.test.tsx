import { afterEach, describe, expect, it, vi } from "vitest"
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router-dom"
import { openPage } from "@/lib/next"
import { openCheckout } from "@/lib/razorpay"
import { useUserStore } from "@/lib/store"
import { serve } from "@/test-server"
import type { AuthConfig, CurrentTeamUser } from "@/types"
import HandoverNotice from "./HandoverNotice"

vi.mock("@/lib/next", () => ({ openPage: vi.fn() }))
vi.mock("@/lib/razorpay", () => ({ openCheckout: vi.fn() }))

afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.unstubAllGlobals()
  vi.mocked(openPage).mockClear()
  useUserStore.setState({ currentUser: null, authConfig: null })
})

const asked = {
  member_id: 2,
  email: "ravi@example.com",
  expires_at: "2027-01-05T10:00:00Z",
  for_me: true,
  needs_payment: false,
}

function open(routes: Parameters<typeof serve>[0]) {
  useUserStore.setState({
    authConfig: { hosted: true } as AuthConfig,
    currentUser: {
      role: "admin",
      user: { email: "ravi@example.com" },
      team: { name: "Acme" },
    } as unknown as CurrentTeamUser,
  })
  const server = serve(routes)
  render(
    <MemoryRouter initialEntries={["/acme/overview"]}>
      <Routes>
        <Route path="/:team/*" element={<HandoverNotice />} />
      </Routes>
    </MemoryRouter>,
  )
  return server
}

describe("HandoverNotice", () => {
  it("shows nothing about a request for somebody else", async () => {
    const { calls } = open({
      "GET /team/handover": { body: { request: { ...asked, for_me: false } } },
    })
    await waitFor(() => expect(calls).toHaveLength(1))
    expect(screen.queryByRole("status")).toBeNull()
  })

  it("makes the person the owner when nothing has to be paid", async () => {
    open({
      "GET /team/handover": { body: { request: asked } },
      "POST /team/handover/accept": { body: { accepted: true } },
    })
    fireEvent.click(await screen.findByRole("button", { name: "Accept" }))
    fireEvent.click(
      await screen.findByRole("button", { name: "Become the owner" }),
    )
    await waitFor(() => expect(openPage).toHaveBeenCalledWith("/acme/users"))
  })

  it("lets the person approve payments first", async () => {
    vi.mocked(openCheckout).mockResolvedValue({
      razorpay_subscription_id: "sub_1",
      razorpay_payment_id: "pay_1",
      razorpay_signature: "sig",
    })
    open({
      "GET /team/handover": {
        body: { request: { ...asked, needs_payment: true } },
      },
      "POST /team/handover/accept": {
        body: {
          accepted: false,
          key_id: "key",
          subscription_id: "sub_1",
          starts_at: "2027-01-20T10:00:00Z",
        },
      },
      "GET /user/me": { body: { role: "owner" } },
    })
    fireEvent.click(await screen.findByRole("button", { name: "Accept" }))
    fireEvent.click(await screen.findByRole("button", { name: "Continue" }))
    expect(await screen.findByText(/paid until 20 January 2027/)).toBeTruthy()

    vi.useFakeTimers({ shouldAdvanceTime: true })
    fireEvent.click(screen.getByRole("button", { name: "Continue to payment" }))
    expect(await screen.findByText("Payments approved")).toBeTruthy()
    await act(() => vi.advanceTimersByTimeAsync(2000))
    await waitFor(() => expect(openPage).toHaveBeenCalledWith("/acme/users"))
  })

  it("refuses, and shows why accepting failed", async () => {
    open({
      "GET /team/handover": [
        { body: { request: asked } },
        { body: { request: asked } },
        { body: { request: null } },
      ],
      "POST /team/handover/accept": {
        status: 409,
        body: { code: "renewing", message: "Accept after that" },
      },
      "DELETE /team/handover": { status: 204 },
    })
    fireEvent.click(await screen.findByRole("button", { name: "Accept" }))
    fireEvent.click(
      await screen.findByRole("button", { name: "Become the owner" }),
    )
    expect(await screen.findByText("Accept after that")).toBeTruthy()
    fireEvent.click(screen.getByRole("button", { name: "Refuse" }))
    await waitFor(() => expect(screen.queryByRole("status")).toBeNull())
  })
})
