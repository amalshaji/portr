import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router-dom"
import { toast } from "sonner"
import { useUserStore } from "@/lib/store"
import Billing from "./Billing"

vi.mock("sonner", () => ({
  toast: { error: vi.fn(), success: vi.fn(), info: vi.fn() },
}))

const payment = {
  razorpay_subscription_id: "sub_1",
  razorpay_payment_id: "pay_1",
  razorpay_signature: "signature",
}

type Options = {
  subscription_id: string
  handler: (value: typeof payment) => void
  modal: { ondismiss: () => void }
}

/** Stands in for Razorpay's script; act decides what the person does. */
function fakeCheckout(
  act: (options: Options, fail: (message: string) => void) => void,
) {
  window.Razorpay = class {
    private fail: (response: { error: { description: string } }) => void =
      () => {}
    private options: Options
    constructor(options: Record<string, unknown>) {
      this.options = options as unknown as Options
    }
    on(_event: string, handler: typeof this.fail) {
      this.fail = handler
    }
    open() {
      act(this.options, (description) => this.fail({ error: { description } }))
    }
  }
}

const plans = [
  { id: "solo", name: "Solo", features: ["One person"], amount: 9900 },
  { id: "team", name: "Team", features: ["Up to 10 people"], amount: 49900 },
]
const none = {
  plan: "",
  paid_until: null,
  next_plan: "",
  overdue: false,
  pauses_at: null,
}
const paidTeam = {
  ...none,
  plan: "team",
  paid_until: "2027-01-14T10:00:00Z",
  next_plan: "team",
}

/** The payment counts at the server once verify-payment has accepted it. */
function stubServer({
  subscription = none as object,
  after = paidTeam as object,
  starts_at = null as string | null,
  verify = new Response('{"verified":true}'),
  invoices = [] as object[],
  usage = null as object | null,
  test_mode = true,
} = {}) {
  let state = subscription
  const json = (value: unknown) => new Response(JSON.stringify(value))
  const fetchMock = vi.fn((url: string) => {
    const path = url.split("/").pop()
    const answers: Record<string, () => Response> = {
      plans: () => json({ plans, given_plan: "", test_mode }),
      subscription: () => json(state),
      overview: () => json({ usage, invoices }),
      subscribe: () =>
        json({ key_id: "rzp_test_x", subscription_id: "sub_1", starts_at }),
      cancel: () => json({ ...state, next_plan: "" }),
      "verify-payment": () => {
        if (verify.ok) state = after
        return verify
      },
    }
    return Promise.resolve(answers[path!]())
  })
  vi.stubGlobal("fetch", fetchMock)
  return fetchMock
}

const show = () =>
  render(
    <MemoryRouter initialEntries={["/acme/billing"]}>
      <Routes>
        <Route path="/:team/billing" element={<Billing />} />
      </Routes>
    </MemoryRouter>,
  )

const press = async (name: string | RegExp) =>
  fireEvent.click(await screen.findByRole("button", { name }))

async function pay() {
  show()
  await press("Choose Team")
}

const setRole = (role: string) =>
  useUserStore.setState({
    currentUser: {
      id: 1,
      secret_key: "key",
      role,
      user: { id: "1", email: "ada@example.com", is_superuser: false },
    },
  })

beforeEach(() => setRole("owner"))

afterEach(() => {
  cleanup()
  vi.useRealTimers()
  delete window.Razorpay
  useUserStore.setState({ currentUser: null })
  vi.unstubAllGlobals()
  vi.clearAllMocks()
})

describe("Billing", () => {
  it("shows the plan once the server has heard about the payment", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    fakeCheckout((options) => options.handler(payment))
    const fetchMock = stubServer()
    await pay()

    expect(await screen.findByRole("status")).toHaveTextContent("Waiting")
    expect(fetchMock).toHaveBeenLastCalledWith(
      "/api/v1/billing/verify-payment",
      expect.objectContaining({ body: JSON.stringify(payment) }),
    )
    expect(screen.getByRole("button", { name: "Choose Team" })).toBeDisabled()

    await vi.advanceTimersByTimeAsync(2000)
    expect(
      await screen.findByRole("button", { name: "Your plan" }),
    ).toBeDisabled()
    expect(toast.success).toHaveBeenCalledTimes(1)
  })

  it("shows an error when the server refuses the payment", async () => {
    fakeCheckout((options) => options.handler(payment))
    stubServer({
      verify: new Response('{"error":"This payment could not be verified"}', {
        status: 400,
      }),
    })
    await pay()

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "could not be verified",
    )
    expect(toast.success).not.toHaveBeenCalled()
  })

  it("reports a failed attempt and a closed window", async () => {
    fakeCheckout((options, fail) => {
      fail("Card declined")
      options.modal.ondismiss()
    })
    const fetchMock = stubServer()
    await pay()

    await waitFor(() => expect(toast.info).toHaveBeenCalled())
    expect(toast.error).toHaveBeenCalledWith("Card declined")
    expect(fetchMock).toHaveBeenCalledTimes(4)
    expect(screen.getByRole("button", { name: "Choose Team" })).toBeEnabled()
  })

  it("says when a later payment starts before the owner approves it", async () => {
    const open = vi.fn()
    fakeCheckout(open)
    stubServer({ subscription: paidTeam, starts_at: "2027-01-14T10:00:00Z" })
    show()
    await press("Move to Solo")

    expect(await screen.findByRole("alertdialog")).toHaveTextContent(
      "Solo starts on 14 January 2027. Until then you keep Team. The first ₹99 is charged on 14 January 2027",
    )
    expect(open).not.toHaveBeenCalled()
    await press("Continue")
    await waitFor(() => expect(open).toHaveBeenCalled())
  })

  it("cancels only after asking, and offers to keep the plan", async () => {
    const fetchMock = stubServer({ subscription: paidTeam })
    show()
    await press("Cancel plan")
    expect(await screen.findByRole("alertdialog")).toHaveTextContent(
      "You keep it until 14 January 2027",
    )
    expect(fetchMock).toHaveBeenCalledTimes(3)

    await press("Cancel plan")
    expect(await screen.findByText("Ends on 14 January 2027")).toBeVisible()
    expect(screen.getByRole("button", { name: "Keep Team" })).toBeEnabled()
    expect(screen.queryByText("Payment method")).not.toBeInTheDocument()
  })

  it("lets the owner pay an overdue bill", async () => {
    const open = vi.fn()
    fakeCheckout(open)
    stubServer({
      subscription: {
        ...paidTeam,
        overdue: true,
        pauses_at: "2999-01-21T10:00:00Z",
      },
      invoices: [
        {
          id: "pay_1",
          plan: "team",
          amount: 49900,
          method: "card",
          paid_at: "2026-12-14T10:00:00Z",
          refunded_at: null,
        },
      ],
    })
    show()

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "₹499 is overdue",
    )
    expect(screen.getByText("14 Dec 2026")).toBeInTheDocument()
    await press("Pay ₹499")
    await waitFor(() => expect(open).toHaveBeenCalled())
  })

  it("says who has to leave before a move to Solo", async () => {
    const use = { used: 1, limit: 5 }
    stubServer({
      subscription: paidTeam,
      usage: {
        data: { used: 23e9, limit: 50e9 },
        data_resets_at: "2027-01-14T10:00:00Z",
        http_tunnels: use,
        tcp_tunnels: use,
        custom_domains: use,
        people: { used: 6, limit: 10 },
      },
    })
    show()
    expect(
      await screen.findByText(
        "To move to Solo, first remove 5 people and invites.",
      ),
    ).toBeVisible()
    expect(screen.getByText("23 of 50 GB")).toBeVisible()
    expect(
      screen.queryByRole("button", { name: "Move to Solo" }),
    ).not.toBeInTheDocument()
  })

  it("mentions test mode only with test keys", async () => {
    const note = /Payments are in test mode/
    stubServer()
    const { unmount } = show()
    expect(await screen.findByText(note)).toBeVisible()
    unmount()

    stubServer({ test_mode: false })
    show()
    await screen.findByRole("button", { name: "Choose Team" })
    expect(screen.queryByText(note)).not.toBeInTheDocument()
  })

  it("asks the server nothing for people who are not the owner", () => {
    setRole("member")
    const fetchMock = stubServer()
    render(
      <MemoryRouter>
        <Billing />
      </MemoryRouter>,
    )

    expect(screen.getByText(/Only the team’s owner/)).toBeInTheDocument()
    expect(fetchMock).not.toHaveBeenCalled()
  })
})
