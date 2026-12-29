import { afterEach, describe, expect, it, vi } from "vitest"
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router-dom"
import { useUserStore } from "@/lib/store"
import { serve } from "@/test-server"
import type { CurrentTeamUser } from "@/types"
import TunnelAccess from "./TunnelAccess"

// jsdom does not have this, and the select calls it when it opens.
Element.prototype.scrollIntoView = vi.fn()

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  useUserStore.setState({ currentUser: null })
})

function open(role: string, routes: Parameters<typeof serve>[0] = {}) {
  useUserStore.setState({
    currentUser: {
      role,
      user: { is_superuser: false },
    } as unknown as CurrentTeamUser,
  })
  const server = serve({
    "GET /team/tunnel-access": { body: { tunnel_access: "public" } },
    "GET /reserved-subdomains/": {
      body: {
        data: [
          {
            subdomain: "hooks",
            created_at: "2026-07-10T12:00:00Z",
            claim_status: "idle",
            access: "",
          },
        ],
        count: 1,
        limit: 3,
        base_domain: "example.test",
      },
    },
    ...routes,
  })
  render(
    <MemoryRouter initialEntries={["/acme/tunnel-access"]}>
      <Routes>
        <Route path="/:team/tunnel-access" element={<TunnelAccess />} />
      </Routes>
    </MemoryRouter>,
  )
  return server
}

describe("TunnelAccess", () => {
  it("saves the team's rule and one for a subdomain", async () => {
    const { sent } = open("admin", {
      "PATCH /team/tunnel-access": {},
      "PATCH /reserved-subdomains/hooks": [{}, {}],
    })
    fireEvent.click(await screen.findByRole("radio", { name: /Only people/ }))
    await waitFor(() =>
      expect(sent("PATCH /team/tunnel-access")).toEqual([
        { tunnel_access: "team" },
      ]),
    )

    const select = await screen.findByRole("combobox", {
      name: "Access for hooks",
    })
    for (const name of ["Anyone", "Same as team"]) {
      fireEvent.keyDown(select, { key: "Enter" })
      fireEvent.click(await screen.findByRole("option", { name }))
      await waitFor(() => expect(select.textContent).toBe(name))
    }
    expect(sent("PATCH /reserved-subdomains/hooks")).toEqual([
      { access: "public" },
      { access: "" },
    ])
  })

  it("goes back to the old rule when saving fails", async () => {
    open("owner", {
      "PATCH /team/tunnel-access": { status: 500, body: { error: "Nope" } },
    })
    fireEvent.click(await screen.findByRole("radio", { name: /Only people/ }))
    await waitFor(() =>
      expect(screen.getByRole("radio", { name: /Anyone/ })).toHaveProperty(
        "checked",
        true,
      ),
    )
  })

  it("shows members the rules without letting them change any", async () => {
    open("member")
    await screen.findAllByRole("radio")
    expect(screen.getByRole("group")).toHaveProperty("disabled", true)
    expect(await screen.findByRole("combobox")).toHaveProperty("disabled", true)
    expect(screen.getByText(/Only team admins/)).toBeTruthy()
  })
})
