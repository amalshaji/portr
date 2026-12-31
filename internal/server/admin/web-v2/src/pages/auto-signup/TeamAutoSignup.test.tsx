import { afterEach, describe, expect, it, vi } from "vitest"
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router-dom"
import { useUserStore } from "@/lib/store"
import { serve } from "@/test-server"
import type { AuthConfig, CurrentTeamUser } from "@/types"
import TeamAutoSignup from "./TeamAutoSignup"

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  useUserStore.setState({ currentUser: null, authConfig: null })
})

const domain = {
  id: 4,
  domain: "acme.test",
  txt_record: "portr-verify=abc",
  verified: false,
}

function open(
  routes: Parameters<typeof serve>[0],
  { role = "admin", plan = { id: "team", max_people: 10 } } = {},
) {
  useUserStore.setState({
    authConfig: { hosted: true } as AuthConfig,
    currentUser: {
      role,
      user: { is_superuser: false },
      team: { name: "Acme" },
    } as unknown as CurrentTeamUser,
  })
  const server = serve({ "GET /team/plan": { body: { plan } }, ...routes })
  render(
    <MemoryRouter initialEntries={["/acme/auto-signup"]}>
      <Routes>
        <Route path="/:team/auto-signup" element={<TeamAutoSignup />} />
      </Routes>
    </MemoryRouter>,
  )
  return server
}

describe("TeamAutoSignup", () => {
  it("adds a domain, verifies it and turns auto signup on", async () => {
    const { sent } = open({
      "GET /team/auto-signup": { body: { enabled: false, domains: [] } },
      "POST /team/auto-signup/domains": { status: 201, body: domain },
      "POST /team/auto-signup/domains/4/verify": [
        {
          status: 409,
          body: { code: "record_not_found", message: "No record yet" },
        },
        { body: { ...domain, verified: true } },
      ],
      "PATCH /team/auto-signup": {
        body: { enabled: true, domains: [{ ...domain, verified: true }] },
      },
    })
    const toggle = await screen.findByRole("switch")
    expect(toggle).toHaveProperty("disabled", true)

    fireEvent.change(screen.getByLabelText("Domain"), {
      target: { value: " acme.test " },
    })
    fireEvent.click(screen.getByRole("button", { name: "Add" }))
    expect(await screen.findByText("portr-verify=abc")).toBeTruthy()
    expect(sent("POST /team/auto-signup/domains")).toEqual([
      { domain: "acme.test" },
    ])

    fireEvent.click(screen.getByRole("button", { name: "Verify acme.test" }))
    expect(await screen.findByText("No record yet")).toBeTruthy()
    fireEvent.click(screen.getByRole("button", { name: "Verify acme.test" }))
    expect(await screen.findByText("Verified")).toBeTruthy()

    fireEvent.click(toggle)
    await waitFor(() =>
      expect(toggle.getAttribute("aria-checked")).toBe("true"),
    )
    expect(sent("PATCH /team/auto-signup")).toEqual([{ enabled: true }])
  })

  it("removes a domain and says when nobody can join", async () => {
    open({
      "GET /team/auto-signup": {
        body: { enabled: true, domains: [{ ...domain, verified: true }] },
      },
      "DELETE /team/auto-signup/domains/4": { status: 204 },
    })
    fireEvent.click(
      await screen.findByRole("button", { name: "Remove acme.test" }),
    )
    expect(await screen.findByText(/Nobody can join this way/)).toBeTruthy()
    expect(screen.queryByText("Verified")).toBeNull()
  })

  it("leads Solo teams to the Team plan", async () => {
    open(
      { "GET /team/auto-signup": { body: { enabled: false, domains: [] } } },
      { role: "owner", plan: { id: "solo", max_people: 1 } },
    )
    const link = await screen.findByRole("link", { name: "Upgrade to Team" })
    expect(link.getAttribute("href")).toBe("/acme/billing")
  })

  it("shows members no settings", () => {
    const { calls } = open({}, { role: "member" })
    expect(screen.getByText(/Only team admins/)).toBeTruthy()
    expect(calls.some((call) => call.route.includes("auto-signup"))).toBe(false)
  })
})
