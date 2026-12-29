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

function stubServer(verify = new Response('{"verified":true}')) {
  let verified = false
  const fetchMock = vi.fn((url: string) =>
    Promise.resolve(
      url.endsWith("/plans")
        ? new Response(
            JSON.stringify({
              // Razorpay's message arrives once the payment was made.
              current_plan: verified ? "team" : "",
              plans: [
                { id: "team", name: "Team", features: ["Up to 10 people"], amount: 49900 },
              ],
            }),
          )
        : url.endsWith("/subscribe")
          ? new Response(
              JSON.stringify({
                key_id: "rzp_test_x",
                subscription_id: "sub_1",
              }),
            )
          : ((verified = verify.ok), verify),
    ),
  )
  vi.stubGlobal("fetch", fetchMock)
  return fetchMock
}

async function pay() {
  render(
    <MemoryRouter initialEntries={["/acme/billing"]}>
      <Routes>
        <Route path="/:team/billing" element={<Billing />} />
      </Routes>
    </MemoryRouter>,
  )
  fireEvent.click(await screen.findByRole("button", { name: "Choose Team" }))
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
    stubServer(
      new Response('{"error":"This payment could not be verified"}', {
        status: 400,
      }),
    )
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
    expect(fetchMock).toHaveBeenCalledTimes(2)
    expect(screen.getByRole("button", { name: "Choose Team" })).toBeEnabled()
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
