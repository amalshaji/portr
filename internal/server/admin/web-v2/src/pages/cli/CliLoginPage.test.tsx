import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import { cleanup, fireEvent, render, screen } from "@testing-library/react"
import { MemoryRouter } from "react-router-dom"
import { openPage } from "@/lib/next"
import { useUserStore } from "@/lib/store"
import CliLoginPage from "./CliLoginPage"

vi.mock("@/lib/next", async (original) => ({
  ...(await original<typeof import("@/lib/next")>()),
  openPage: vi.fn(),
}))

const state = "s".repeat(32)
const challenge = "a".repeat(64)
const address = `/cli/login?port=50123&state=${state}&challenge=${challenge}&name=asha-laptop%2C+macOS`
const callback = `http://127.0.0.1:50123/callback?code=c&state=${state}`
const acme = { id: 1, name: "Acme", slug: "acme" }

const reply = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status })

function open({
  path = address,
  teams = reply([acme]),
  authorize = reply({ redirect_to: callback }),
  hosted = false,
}: {
  path?: string
  teams?: Response
  authorize?: Response
  hosted?: boolean
} = {}) {
  const fetchMock = vi.fn((url: string, init?: RequestInit) => {
    void init
    if (url.endsWith("/auth-config")) {
      return Promise.resolve(
        reply({
          github_auth_enabled: true,
          google_auth_enabled: hosted,
          password_enabled: !hosted,
          hosted,
        }),
      )
    }
    if (url.endsWith("/me/teams")) return Promise.resolve(teams)
    if (url.endsWith("/user/me")) {
      return Promise.resolve(reply({ user: { email: "asha@example.com" } }))
    }
    return Promise.resolve(authorize)
  })
  vi.stubGlobal("fetch", fetchMock)
  render(
    <MemoryRouter initialEntries={[path]}>
      <CliLoginPage />
    </MemoryRouter>,
  )
  return () => {
    const call = fetchMock.mock.calls.find(([url]) =>
      url.endsWith("/cli/authorize"),
    )
    return call && JSON.parse(String(call[1]?.body))
  }
}

beforeEach(() => {
  sessionStorage.clear()
  useUserStore.setState({ authConfig: null })
})

afterEach(() => {
  cleanup()
  vi.clearAllMocks()
  vi.unstubAllGlobals()
})

describe("CliLoginPage", () => {
  it("connects only after a click", async () => {
    const sent = open()
    expect(await screen.findByText("asha-laptop, macOS")).toBeInTheDocument()
    expect(await screen.findByText("asha@example.com")).toBeInTheDocument()
    expect(sent()).toBeUndefined()

    fireEvent.click(screen.getByRole("button", { name: "Connect" }))
    await vi.waitFor(() => expect(openPage).toHaveBeenCalledWith(callback))
    expect(sent()).toEqual({
      port: 50123,
      state,
      challenge,
      team: "acme",
      cancel: false,
    })
  })

  it("tells the command line when someone cancels", async () => {
    const sent = open()
    fireEvent.click(await screen.findByRole("button", { name: "Cancel" }))
    await vi.waitFor(() => expect(openPage).toHaveBeenCalled())
    expect(sent()).toMatchObject({ cancel: true })
    expect(sessionStorage).toHaveLength(0)
  })

  it("shows why connecting failed, and allows another try", async () => {
    open({ authorize: reply({ message: "You are not in this team" }, 404) })
    fireEvent.click(await screen.findByRole("button", { name: "Connect" }))
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "You are not in this team",
    )
    expect(screen.getByRole("button", { name: "Connect" })).toBeEnabled()
    expect(openPage).not.toHaveBeenCalled()
  })

  it("comes back here after signing in", async () => {
    open({ teams: reply({}, 401) })
    const next = `?next=${encodeURIComponent(address)}`
    expect(
      await screen.findByRole("link", { name: "Continue with GitHub" }),
    ).toHaveAttribute("href", `/api/v1/auth/github${next}`)
    expect(
      screen.getByRole("link", { name: "Log in with a password" }),
    ).toHaveAttribute("href", `/${next}`)
    expect(screen.queryByText("Continue with Google")).toBeNull()
    expect(screen.queryByText("Create an account")).toBeNull()
  })

  it("offers sign-up but no password on a hosted server", async () => {
    open({ teams: reply({}, 401), hosted: true })
    expect(await screen.findByText("Continue with Google")).toBeInTheDocument()
    expect(screen.getByText("Create an account")).toBeInTheDocument()
    expect(screen.queryByText("Log in with a password")).toBeNull()
  })

  it("explains what to do without a team", async () => {
    open({ teams: reply(null), hosted: true })
    expect(
      await screen.findByRole("link", { name: "Create a team" }),
    ).toHaveAttribute("href", "/new-team")
    cleanup()
    useUserStore.setState({ authConfig: null })
    open({ teams: reply(null) })
    expect(
      await screen.findByText("You’re not in a team yet"),
    ).toBeInTheDocument()
  })

  it.each([
    `/cli/login`,
    address.replace("50123", "80"),
    address.replace(state, "short"),
    address.replace(challenge, "zz"),
  ])("refuses an incomplete link %#", (path) => {
    open({ path })
    expect(screen.getByText("This link is not complete")).toBeInTheDocument()
  })

  it("shows how it ended", () => {
    sessionStorage.setItem(
      "portr-cli-login-team",
      JSON.stringify({ name: "Acme", slug: "acme" }),
    )
    open({ path: "/cli/login?result=connected" })
    expect(screen.getByText("You’re connected")).toBeInTheDocument()
    expect(screen.getByText(/Signed in to Acme/)).toBeInTheDocument()
    expect(
      screen.getByRole("link", { name: "Open the dashboard" }),
    ).toHaveAttribute("href", "/acme/overview")
    cleanup()
    open({ path: "/cli/login?result=cancelled" })
    expect(screen.getByText("Nothing was connected")).toBeInTheDocument()
    cleanup()
    open({ path: "/cli/login?result=failed" })
    expect(
      screen.getByText("This machine was not connected"),
    ).toBeInTheDocument()
  })
})
