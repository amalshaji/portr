import { afterEach, describe, expect, it, vi } from "vitest"
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router-dom"
import { useUserStore } from "@/lib/store"
import type { CurrentTeamUser } from "@/types"
import UsersPage from "./UsersPage"

vi.mock("sonner", () => ({ toast: { error: vi.fn(), success: vi.fn() } }))

afterEach(() => {
  cleanup()
  useUserStore.setState({ currentUser: null })
  vi.unstubAllGlobals()
})

const person = (id: number, name: string, role: string, superuser = false) => ({
  id,
  role,
  created_at: "2026-07-10T12:00:00Z",
  user: {
    first_name: name,
    last_name: "",
    email: `${name.toLowerCase()}@example.com`,
    is_superuser: superuser,
  },
})
const people = [
  person(1, "Ada", "admin"),
  person(2, "Lin", "member"),
  person(3, "Root", "admin", true),
]

function renderPage(currentUser: unknown) {
  useUserStore.setState({ currentUser: currentUser as CurrentTeamUser })
  const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
    Promise.resolve(
      init?.method === "DELETE"
        ? new Response(null, { status: 204 })
        : new Response(JSON.stringify({ data: people, count: people.length }), {
            status: 200,
            headers: { "Content-Type": "application/json" },
          }),
    ),
  )
  vi.stubGlobal("fetch", fetchMock)
  render(
    <MemoryRouter initialEntries={["/acme/users"]}>
      <Routes>
        <Route path="/:team/users" element={<UsersPage />} />
      </Routes>
    </MemoryRouter>,
  )
  return fetchMock
}

describe("UsersPage", () => {
  it("only offers actions on people an admin can remove", async () => {
    const fetchMock = renderPage(people[0])

    const menu = await screen.findByRole("button", { name: "More for Lin" })
    expect(screen.getAllByRole("button", { name: /^More for/ })).toHaveLength(1)

    fireEvent.keyDown(menu, { key: "Enter" })
    fireEvent.click(await screen.findByRole("menuitem", { name: "Remove from team" }))
    fireEvent.click(await screen.findByRole("button", { name: "Remove" }))

    await waitFor(() =>
      expect(fetchMock).toHaveBeenCalledWith(
        "/api/v1/team/users/2",
        expect.objectContaining({ method: "DELETE" }),
      ),
    )
  })

  it("is read only for members", async () => {
    renderPage(people[1])

    expect(await screen.findByText("ada@example.com")).toBeInTheDocument()
    expect(screen.queryByRole("button")).not.toBeInTheDocument()
  })
})
