import { StrictMode } from "react"
import { afterEach, describe, expect, it, vi } from "vitest"
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react"
import { MemoryRouter } from "react-router-dom"
import { openPage } from "@/lib/next"
import { serve } from "@/test-server"
import LinkAccount from "./LinkAccount"

vi.mock("@/lib/next", async (original) => ({
  ...(await original<typeof import("@/lib/next")>()),
  openPage: vi.fn(),
}))

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  vi.mocked(openPage).mockClear()
  window.history.replaceState(null, "", "/")
})

const waiting = {
  email: "asha@example.com",
  sent: false,
  has_account: true,
  connect: { provider: "github", name: "asha" },
}

function open(address: string, routes: Parameters<typeof serve>[0]) {
  window.history.replaceState(null, "", address)
  const server = serve(routes)
  render(
    <StrictMode>
      <MemoryRouter>
        <LinkAccount />
      </MemoryRouter>
    </StrictMode>,
  )
  return server
}

const enter = async (code: string, button: string) => {
  fireEvent.change(await screen.findByLabelText("Code"), {
    target: { value: code },
  })
  fireEvent.click(screen.getByRole("button", { name: button }))
}

describe("LinkAccount", () => {
  it("sends one code, then connects the account and goes back", async () => {
    const { sent } = open("/link-account?next=%2Facme%2Fconnect", {
      "GET /auth/code": { body: waiting },
      "POST /auth/code": { body: { email: waiting.email } },
      "POST /auth/code/verify": [
        { status: 400, body: { code: "code_wrong", message: "Not right" } },
        { body: { redirect_to: "/acme/connect" } },
      ],
    })
    await screen.findByText(/we sent to/)
    expect(sent("POST /auth/code")).toEqual([{}])

    await enter("111 111", "Connect GitHub")
    expect(await screen.findByText("Not right")).toBeTruthy()
    await enter("222222", "Connect GitHub")
    await waitFor(() => expect(openPage).toHaveBeenCalledWith("/acme/connect"))
    expect(sent("POST /auth/code/verify")).toEqual([
      { code: "111111", next: "/acme/connect" },
      { code: "222222", next: "/acme/connect" },
    ])
  })

  it("does not send another code when the page is opened again", async () => {
    const { sent } = open("/link-account", {
      "GET /auth/code": { body: { ...waiting, sent: true } },
    })
    await screen.findByText(/we sent to/)
    expect(sent("POST /auth/code")).toEqual([])
  })

  it("asks for an address without saying whether it has an account", async () => {
    const { sent } = open("/link-account", {
      "GET /auth/code": { body: { ...waiting, email: "", has_account: false } },
      "POST /auth/code": { body: { email: "new@example.com" } },
    })
    fireEvent.change(await screen.findByLabelText("Email address"), {
      target: { value: "new@example.com" },
    })
    fireEvent.click(screen.getByRole("button", { name: "Send code" }))
    expect(await screen.findByText("Check your email")).toBeTruthy()
    expect(screen.queryByText(/already have/)).toBeNull()
    expect(sent("POST /auth/code")).toEqual([{ email: "new@example.com" }])
  })

  it("starts again with GitHub or Google once the code is gone", async () => {
    open("/link-account?next=%2Facme%2Fconnect", {
      "GET /auth/code": { status: 404, body: { code: "code_expired" } },
    })
    const github = await screen.findByRole("link", {
      name: "Continue with GitHub",
    })
    expect(github.getAttribute("href")).toBe(
      "/api/v1/auth/github?next=%2Facme%2Fconnect",
    )
  })

  it("disconnects a stranger's account and replaces every secret key", async () => {
    const accounts = [
      { provider: "github", name: "stranger", email: "" },
      { provider: "google", name: "Asha", email: "" },
    ]
    const { calls } = open("/link-account?review=1&next=%2Facme%2Fconnect", {
      "GET /user/me/identities": [
        // Strict mode loads twice.
        { body: { data: accounts, can_disconnect: true } },
        { body: { data: accounts, can_disconnect: true } },
        { body: { data: [accounts[1]], can_disconnect: false } },
      ],
      "DELETE /user/me/identities/github": { status: 204 },
      "GET /user/me/teams": { body: [{ slug: "acme" }, { slug: "beta" }] },
      "PATCH /user/me/rotate-secret-key": {},
    })
    fireEvent.click((await screen.findAllByText("This isn’t me"))[0])
    fireEvent.click(await screen.findByText("Get a new secret key"))
    await screen.findByText("Your secret keys are new")
    expect(screen.queryByText("stranger")).toBeNull()
    expect(
      calls.filter((call) => call.route.startsWith("PATCH")).map((c) => c.team),
    ).toEqual(["acme", "beta"])

    fireEvent.click(screen.getByRole("button", { name: "Continue" }))
    expect(openPage).toHaveBeenCalledWith("/acme/connect")
  })
})
