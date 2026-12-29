import { afterEach, describe, expect, it, vi } from "vitest"
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react"
import { openPage } from "@/lib/next"
import { serve } from "@/test-server"
import AcceptInvite from "./AcceptInvite"

vi.mock("@/lib/next", () => ({ openPage: vi.fn() }))

afterEach(() => {
  cleanup()
  sessionStorage.clear()
  vi.unstubAllGlobals()
  vi.mocked(openPage).mockClear()
  window.history.replaceState(null, "", "/")
})

const invite = {
  team_name: "Acme",
  email: "priya@example.com",
  role: "member",
  invited_by: "asha@example.com",
  expires_at: "2027-01-05T10:00:00Z",
  signed_in_as: null as string | null,
}

function open(address: string, routes: Parameters<typeof serve>[0]) {
  window.history.replaceState(null, "", address)
  const server = serve(routes)
  render(<AcceptInvite />)
  return server
}

describe("AcceptInvite", () => {
  it("keeps the token out of the address and through signing in", async () => {
    open("/invite#token=abc", { "POST /invite": { body: invite } })
    const google = await screen.findByRole("link", {
      name: "Continue with Google",
    })
    expect(google.getAttribute("href")).toBe("/api/v1/auth/google?next=%2Finvite")
    expect(window.location.hash).toBe("")

    cleanup()
    const { sent } = open("/invite", {
      "POST /invite": { body: { ...invite, signed_in_as: "Priya@example.com" } },
      "POST /invite/accept": { body: { redirect_to: "/acme/overview" } },
    })
    fireEvent.click(await screen.findByRole("button", { name: "Join team" }))
    await waitFor(() => expect(openPage).toHaveBeenCalledWith("/acme/overview"))
    expect(sent("POST /invite/accept")).toEqual([{ token: "abc" }])
    expect(sessionStorage).toHaveLength(0)
  })

  it("offers to log out of another account", async () => {
    open("/invite#token=abc", {
      "POST /invite": { body: { ...invite, signed_in_as: "ravi@example.com" } },
      "POST /auth/logout": {},
    })
    expect(await screen.findByText(/signed in as ravi@example.com/)).toBeTruthy()
    expect(screen.queryByRole("button", { name: "Join team" })).toBeNull()
    fireEvent.click(screen.getByRole("button", { name: /Log out/ }))
    expect(
      await screen.findByRole("link", { name: "Continue with GitHub" }),
    ).toBeTruthy()
  })

  it("shows why joining failed", async () => {
    open("/invite#token=abc", {
      "POST /invite": { body: { ...invite, signed_in_as: invite.email } },
      "POST /invite/accept": {
        status: 403,
        body: { code: "people_limit", message: "The team is full" },
      },
    })
    fireEvent.click(await screen.findByRole("button", { name: "Join team" }))
    expect(await screen.findByText("The team is full")).toBeTruthy()
  })

  it("says so when the invite is gone or there is none", async () => {
    open("/invite#token=old", {
      "POST /invite": { status: 404, body: { code: "invite_gone" } },
    })
    expect(await screen.findByText("This invite no longer works")).toBeTruthy()
    cleanup()
    const { calls } = open("/invite", {})
    expect(screen.getByText("This invite no longer works")).toBeTruthy()
    expect(calls).toHaveLength(0)
  })
})
