import { afterEach, describe, expect, it, vi } from "vitest"
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react"
import { MemoryRouter } from "react-router-dom"
import { openPage } from "@/lib/next"
import { useUserStore } from "@/lib/store"
import { serve } from "@/test-server"
import HomePage from "./HomePage"

vi.mock("@/lib/next", async (original) => ({
  ...(await original<typeof import("@/lib/next")>()),
  openPage: vi.fn(),
}))

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  vi.mocked(openPage).mockClear()
  useUserStore.setState({ authConfig: null })
  window.history.replaceState(null, "", "/")
})

const selfHosted = {
  is_first_signup: false,
  github_auth_enabled: true,
  google_auth_enabled: false,
  password_enabled: true,
  hosted: false,
  billing_enabled: false,
  lowest_price: 0,
}
const hosted = {
  ...selfHosted,
  google_auth_enabled: true,
  password_enabled: false,
  hosted: true,
  billing_enabled: true,
  lowest_price: 9900,
}

function open(config: object, address = "/", signUp = false) {
  window.history.replaceState(null, "", address)
  // jsdom has none, and the checkbox measures itself.
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    },
  )
  const server = serve({
    "GET /auth/auth-config": { body: config },
    "POST /auth/login": { body: { redirect_to: "/acme/overview" } },
  })
  render(
    <MemoryRouter initialEntries={[address]}>
      <HomePage signUp={signUp} />
    </MemoryRouter>,
  )
  return server
}

async function logIn() {
  fireEvent.change(await screen.findByLabelText("Email address"), {
    target: { value: "asha@example.com" },
  })
  fireEvent.change(screen.getByLabelText("Password"), {
    target: { value: "password1234" },
  })
  fireEvent.click(screen.getByRole("button", { name: "Log in" }))
}

describe("HomePage", () => {
  it("offers only GitHub and Google on a hosted server", async () => {
    open(hosted, "/?next=%2Facme%2Fconnect%3Fa%3D1")
    const google = await screen.findByRole("link", {
      name: "Continue with Google",
    })
    expect(google.getAttribute("href")).toBe(
      "/api/v1/auth/google?next=%2Facme%2Fconnect%3Fa%3D1",
    )
    expect(screen.queryByLabelText("Email address")).toBeNull()
    expect(screen.queryByLabelText("Password")).toBeNull()
    expect(
      screen.getByRole("link", { name: "Create an account" }).getAttribute("href"),
    ).toBe("/signup?next=%2Facme%2Fconnect%3Fa%3D1")
  })

  it("names the lowest price when someone signs up", async () => {
    open(hosted, "/signup", true)
    expect(await screen.findByText(/from ₹99 a month/)).toBeTruthy()
  })

  it("has no sign-up page on a self-hosted server", async () => {
    open(selfHosted, "/signup", true)
    expect(await screen.findByText("This page does not exist")).toBeTruthy()
  })

  it("keeps the password form on a self-hosted server", async () => {
    open(selfHosted)
    await logIn()
    await waitFor(() => expect(openPage).toHaveBeenCalledWith("/acme/overview"))
    expect(screen.queryByRole("link", { name: "Continue with Google" })).toBeNull()
  })

  it("goes back to the page asked for after a password sign-in", async () => {
    open(selfHosted, "/?next=%2Ftunnel-login%3Fto%3Dx")
    await logIn()
    await waitFor(() => expect(openPage).toHaveBeenCalledWith("/tunnel-login?to=x"))
  })

  it("never leaves for another site", async () => {
    open(selfHosted, "/?next=https%3A%2F%2Fevil.example")
    await logIn()
    await waitFor(() => expect(openPage).toHaveBeenCalledWith("/acme/overview"))
  })

  it("says so when the server does not answer", async () => {
    vi.spyOn(console, "error").mockImplementation(() => {})
    serve({ "GET /auth/auth-config": { status: 503 } })
    render(<HomePage />, { wrapper: MemoryRouter })
    expect(await screen.findByText("Portr is not answering")).toBeTruthy()
  })
})
