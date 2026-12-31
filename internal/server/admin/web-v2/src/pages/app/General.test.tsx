import { afterEach, describe, expect, it, vi } from "vitest"
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router-dom"
import { openPage } from "@/lib/next"
import { useUserStore } from "@/lib/store"
import { serve } from "@/test-server"
import type { AuthConfig, CurrentTeamUser } from "@/types"
import General from "./General"

vi.mock("@/lib/next", () => ({ openPage: vi.fn() }))

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  useUserStore.setState({ currentUser: null, authConfig: null })
})

function open(
  routes: Parameters<typeof serve>[0] = {},
  { role = "owner", hosted = true, plan = "team" } = {},
) {
  useUserStore.setState({
    authConfig: { hosted } as AuthConfig,
    currentUser: {
      role,
      user: { is_superuser: false },
      team: { id: 1, name: "Acme", slug: "acme" },
    } as unknown as CurrentTeamUser,
  })
  const server = serve({
    "GET /team/plan": { body: { plan: { id: plan } } },
    "GET /team/tunnel-access": { body: { tcp_access: "everyone" } },
    ...routes,
  })
  render(
    <MemoryRouter initialEntries={["/acme/general"]}>
      <Routes>
        <Route path="/:team/general" element={<General />} />
      </Routes>
    </MemoryRouter>,
  )
  return server
}

// jsdom does not have this, and the select calls it when it opens.
Element.prototype.scrollIntoView = vi.fn()

describe("General", () => {
  it("renames the team everywhere", async () => {
    const { sent } = open({ "PATCH /team/": { body: { name: "Acme Labs" } } })
    const save = screen.getByRole("button", { name: "Save name" })
    expect(save).toHaveProperty("disabled", true)
    fireEvent.change(screen.getByLabelText("Team name"), {
      target: { value: "Acme Labs " },
    })
    fireEvent.click(save)
    await waitFor(() =>
      expect(useUserStore.getState().currentUser?.team?.name).toBe("Acme Labs"),
    )
    expect(sent("PATCH /team/")).toEqual([{ name: "Acme Labs" }])
  })

  it("puts the TCP choice back when saving fails", async () => {
    const { sent } = open(
      { "PATCH /team/tunnel-access": { status: 500, body: { error: "Nope" } } },
      { role: "admin", hosted: false },
    )
    const select = await screen.findByRole("combobox")
    fireEvent.keyDown(select, { key: "Enter" })
    fireEvent.click(await screen.findByRole("option", { name: "Only admins" }))
    expect(await screen.findByText("Nope")).toBeTruthy()
    expect(select.textContent).toBe("Everyone in the team")
    expect(sent("PATCH /team/tunnel-access")).toEqual([{ tcp_access: "admins" }])
  })

  it("deletes the team once its name is typed", async () => {
    const { sent } = open({ "DELETE /team/": { body: { status: "ok" } } })
    fireEvent.click(screen.getByRole("button", { name: "Delete team" }))
    const confirm = await screen.findByRole("button", { name: "Delete team" })
    expect(confirm).toHaveProperty("disabled", true)
    fireEvent.change(screen.getByLabelText(/to confirm/), {
      target: { value: "Acme" },
    })
    fireEvent.click(confirm)
    await waitFor(() => expect(openPage).toHaveBeenCalledWith("/"))
    expect(sent("DELETE /team/")).toEqual([{ name: "Acme" }])
  })

  it("offers deleting only to owners of hosted teams", () => {
    open({}, { role: "admin" })
    expect(screen.queryByRole("button", { name: "Delete team" })).toBeNull()
    cleanup()
    open({}, { role: "admin", hosted: false })
    expect(screen.queryByRole("button", { name: "Delete team" })).toBeNull()
  })

  it("has no TCP choice on Solo, and nothing for members", async () => {
    open({}, { plan: "solo" })
    expect(await screen.findByText(/only person in this team/)).toBeTruthy()
    cleanup()
    open({}, { role: "member" })
    expect(screen.getByText(/Only team admins/)).toBeTruthy()
  })
})
