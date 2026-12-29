import { afterEach, describe, expect, it, vi } from "vitest"
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router-dom"
import { openPage } from "@/lib/next"
import { useUserStore } from "@/lib/store"
import { serve } from "@/test-server"
import type { AuthConfig, CurrentTeamUser } from "@/types"
import MyAccount from "./MyAccount"

vi.mock("@/lib/next", async (original) => ({
  ...(await original<typeof import("@/lib/next")>()),
  openPage: vi.fn(),
}))

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  vi.mocked(openPage).mockClear()
  useUserStore.setState({ currentUser: null, authConfig: null })
})

const hosted = {
  hosted: true,
  password_enabled: false,
  github_auth_enabled: true,
  google_auth_enabled: true,
} as AuthConfig

const github = { provider: "github", name: "asha", email: "", avatar_url: "" }

const user = (email: string) =>
  ({ secret_key: "k", role: "owner", user: { email } }) as CurrentTeamUser

function open(
  routes: Parameters<typeof serve>[0],
  config: AuthConfig = hosted,
  search = "",
) {
  useUserStore.setState({
    currentUser: user("asha@example.com"),
    authConfig: config,
  })
  const server = serve(routes)
  render(
    <MemoryRouter initialEntries={[`/acme/my-account${search}`]}>
      <Routes>
        <Route path="/:team/my-account" element={<MyAccount />} />
      </Routes>
    </MemoryRouter>,
  )
  return server
}

describe("Ways to sign in", () => {
  it("connects another account and keeps the last one", async () => {
    const { sent } = open({
      "GET /user/me/identities": {
        body: { data: [github], can_disconnect: false },
      },
      "POST /user/me/identities/google/connect": {
        body: { redirect_to: "https://accounts.google.com/x" },
      },
    })
    await screen.findByText("Connected as asha")
    expect(
      screen.getByRole<HTMLButtonElement>("button", {
        name: "Disconnect GitHub",
      }).disabled,
    ).toBe(true)
    fireEvent.click(screen.getByRole("button", { name: "Connect Google" }))
    await waitFor(() =>
      expect(openPage).toHaveBeenCalledWith("https://accounts.google.com/x"),
    )
    expect(sent("POST /user/me/identities/google/connect")).toEqual([
      { next: "/acme/my-account" },
    ])
  })

  it("disconnects an account when another one is left", async () => {
    open({
      "GET /user/me/identities": [
        {
          body: {
            data: [github, { ...github, provider: "google" }],
            can_disconnect: true,
          },
        },
        {
          body: {
            data: [{ ...github, provider: "google" }],
            can_disconnect: false,
          },
        },
      ],
      "DELETE /user/me/identities/github": { status: 204 },
    })
    fireEvent.click(
      await screen.findByRole("button", { name: "Disconnect GitHub" }),
    )
    expect(
      await screen.findByRole("button", { name: "Connect GitHub" }),
    ).toBeTruthy()
  })

  it("explains why an account was not connected", async () => {
    open(
      {
        "GET /user/me/identities": {
          body: { data: [github], can_disconnect: false },
        },
      },
      hosted,
      "?connect_error=account_taken",
    )
    expect(
      await screen.findByText(/already connected to another Portr account/),
    ).toBeTruthy()
  })

  it("stays away on servers with passwords only", async () => {
    const { calls } = open(
      { "GET /user/me/identities": { body: { data: [], can_disconnect: true } } },
      {
        ...hosted,
        hosted: false,
        password_enabled: true,
        github_auth_enabled: false,
        google_auth_enabled: false,
      },
    )
    await waitFor(() => expect(calls).toHaveLength(1))
    expect(screen.queryByText("Ways to sign in")).toBeNull()
    expect(screen.queryByText("Change email")).toBeNull()
    expect(screen.getByLabelText("New password")).toBeTruthy()
  })
})

describe("Email address", () => {
  it("changes after the code sent to the new address", async () => {
    const { sent } = open({
      "GET /user/me/identities": {
        body: { data: [github], can_disconnect: false },
      },
      "POST /user/me/email": [
        { status: 400, body: { code: "same_email", message: "Same one" } },
        {},
      ],
      "POST /user/me/email/verify": {},
      "GET /user/me": { body: user("new@example.com") },
    })
    expect(screen.queryByLabelText("New password")).toBeNull()
    fireEvent.click(screen.getByRole("button", { name: "Change email" }))
    fireEvent.change(screen.getByLabelText("New email address"), {
      target: { value: "asha@example.com" },
    })
    fireEvent.click(screen.getByRole("button", { name: "Send code" }))
    await screen.findByText("Same one")
    fireEvent.change(screen.getByLabelText("New email address"), {
      target: { value: "new@example.com" },
    })
    fireEvent.click(screen.getByRole("button", { name: "Send code" }))
    fireEvent.change(await screen.findByLabelText("Code"), {
      target: { value: "123456" },
    })
    fireEvent.click(screen.getByRole("button", { name: "Change email" }))
    expect(await screen.findByText("new@example.com")).toBeTruthy()
    expect(sent("POST /user/me/email/verify")).toEqual([{ code: "123456" }])
  })
})
