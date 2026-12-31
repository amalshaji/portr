import { afterEach, describe, expect, it, vi } from "vitest"
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react"
import { MemoryRouter } from "react-router-dom"
import { openPage } from "@/lib/next"
import { useUserStore } from "@/lib/store"
import { serve } from "@/test-server"
import NewTeam from "./NewTeam"

vi.mock("@/lib/next", async (original) => ({
  ...(await original<typeof import("@/lib/next")>()),
  openPage: vi.fn(),
}))

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  vi.mocked(openPage).mockClear()
  useUserStore.setState({ authConfig: null })
})

function open(
  routes: Parameters<typeof serve>[0],
  teams: { id: number; name: string }[] = [],
  config: object = { hosted: true, billing_enabled: true },
) {
  const server = serve({
    "GET /auth/auth-config": { body: config },
    "GET /user/me/open-teams": {
      body: { data: teams, email: "asha@example.com", email_confirmed: false },
    },
    ...routes,
  })
  render(<NewTeam />, { wrapper: MemoryRouter })
  return server
}

const type = (label: string, value: string) =>
  fireEvent.change(screen.getByLabelText(label), { target: { value } })
const create = () =>
  fireEvent.click(screen.getByRole("button", { name: "Create team" }))

describe("NewTeam", () => {
  it("creates a team at the address that follows the name", async () => {
    const { sent } = open({ "POST /team/": { body: { slug: "r-d" } } })
    await screen.findByLabelText("Team name")
    type("Team name", "R & D")
    create()
    await waitFor(() => expect(openPage).toHaveBeenCalledWith("/r-d/choose-plan"))
    expect(sent("POST /team/")).toEqual([{ name: "R & D", slug: "r-d" }])
  })

  it("lets the person choose another address when one is taken", async () => {
    const { sent } = open(
      {
        "POST /team/": [
          { status: 400, body: { code: "slug_taken", error: "Taken" } },
          { body: { slug: "acme-in" } },
        ],
      },
      [],
      { hosted: true, billing_enabled: false },
    )
    await screen.findByLabelText("Team name")
    type("Team name", "Acme")
    create()
    expect(await screen.findByText("Taken")).toBeTruthy()
    type("Team URL", "Acme in")
    create()
    await waitFor(() =>
      expect(openPage).toHaveBeenCalledWith("/acme-in/overview"),
    )
    expect(sent("POST /team/")[1]).toEqual({ name: "Acme", slug: "acme-in" })
  })

  it("asks for a name and for an address it can use", async () => {
    const { sent } = open({})
    await screen.findByLabelText("Team name")
    create()
    expect(screen.getByText("Give your team a name.")).toBeTruthy()
    type("Team name", "പോർട്ടർ")
    create()
    expect(screen.getByText(/Add a URL/)).toBeTruthy()
    expect(sent("POST /team/")).toEqual([])
  })

  it("joins a team after a code confirms the email address", async () => {
    const { sent } = open(
      {
        "POST /user/me/open-teams/7/join": [
          { status: 409, body: { code: "email_not_confirmed" } },
          { body: { redirect_to: "/acme/overview" } },
        ],
        "POST /user/me/email/confirm": {},
        "POST /user/me/email/verify": {},
      },
      [{ id: 7, name: "Acme" }],
    )
    fireEvent.click(await screen.findByRole("button", { name: "Join Acme" }))
    fireEvent.change(await screen.findByLabelText("Code"), {
      target: { value: "123456" },
    })
    fireEvent.click(screen.getByRole("button", { name: "Join team" }))
    await waitFor(() => expect(openPage).toHaveBeenCalledWith("/acme/overview"))
    expect(sent("POST /user/me/email/verify")).toEqual([{ code: "123456" }])
  })

  it("does not exist on a self-hosted server", async () => {
    open({}, [], { hosted: false })
    expect(await screen.findByText("This page does not exist")).toBeTruthy()
  })
})
