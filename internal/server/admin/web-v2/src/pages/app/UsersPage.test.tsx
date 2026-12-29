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
import { openPage } from "@/lib/next"
import { serve } from "@/test-server"
import type { AuthConfig, CurrentTeamUser } from "@/types"
import UsersPage from "./UsersPage"

vi.mock("sonner", () => ({ toast: { error: vi.fn(), success: vi.fn() } }))

vi.mock("@/lib/next", () => ({ openPage: vi.fn() }))

afterEach(() => {
  cleanup()
  useUserStore.setState({ currentUser: null, authConfig: null })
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

describe("UsersPage on a hosted server", () => {
  const owner = person(1, "Asha", "owner")
  const admin = person(2, "Ravi", "admin")
  const member = person(3, "Priya", "member")
  const invite = {
    id: 9,
    email: "dev@example.com",
    role: "member",
    expired: false,
  }

  function open(
    currentUser: unknown,
    routes: Parameters<typeof serve>[0] = {},
    plan = { id: "team", max_people: 10 },
  ) {
    useUserStore.setState({
      currentUser: currentUser as CurrentTeamUser,
      authConfig: { hosted: true, billing_enabled: true } as AuthConfig,
    })
    const server = serve({
      "GET /team/plan": { body: { plan } },
      "GET /team/users?page=1&page_size=100": {
        body: { data: [member, admin, owner], count: 3 },
      },
      "GET /team/invites": { body: { data: [invite] } },
      "GET /team/handover": { body: { request: null } },
      ...routes,
    })
    render(
      <MemoryRouter initialEntries={["/acme/users"]}>
        <Routes>
          <Route path="/:team/users" element={<UsersPage />} />
          <Route path="/:team/billing" element={<p>Billing page</p>} />
        </Routes>
      </MemoryRouter>,
    )
    return server
  }

  const menu = async (name: string, item: string) => {
    fireEvent.keyDown(
      await screen.findByRole("button", { name: `More for ${name}` }),
      { key: "Enter" },
    )
    fireEvent.click(await screen.findByRole("menuitem", { name: item }))
  }

  it("lists the owner first and open invites last", async () => {
    open(owner)
    await screen.findByText("Invite pending")
    const rows = screen.getAllByRole("row").map((row) => row.textContent)
    expect(rows.map((row) => row?.match(/Asha|Ravi|Priya|dev@/)?.[0])).toEqual(
      [undefined, "Asha", "Ravi", "Priya", "dev@"],
    )
  })

  it("invites by email and says how much room is left", async () => {
    const { sent } = open(owner, {
      "POST /team/invites": { status: 201, body: { email: "new@example.com" } },
    })
    await screen.findByText("Invite pending")
    fireEvent.click(screen.getByRole("button", { name: "Invite user" }))
    expect(await screen.findByText(/room for 6 more people/)).toBeTruthy()
    fireEvent.change(screen.getByLabelText("Email"), {
      target: { value: "new@example.com" },
    })
    fireEvent.click(screen.getByRole("button", { name: "Send invite" }))
    await waitFor(() =>
      expect(sent("POST /team/invites")).toEqual([
        { email: "new@example.com", role: "member" },
      ]),
    )
  })

  it("sends an invite again and cancels one", async () => {
    const { calls } = open(owner, {
      "POST /team/invites/9/resend": {},
      "DELETE /team/invites/9": { status: 204 },
    })
    await menu("dev@example.com", "Send invite again")
    await menu("dev@example.com", "Cancel invite")
    fireEvent.click(await screen.findByRole("button", { name: "Cancel invite" }))
    await waitFor(() =>
      expect(calls.map((call) => call.route)).toEqual(
        expect.arrayContaining([
          "POST /team/invites/9/resend",
          "DELETE /team/invites/9",
        ]),
      ),
    )
  })

  it("lets admins change roles, but not the owner's or their own", async () => {
    open(admin)
    expect(
      await screen.findByRole("combobox", { name: "Role of Priya" }),
    ).toBeTruthy()
    expect(screen.getAllByRole("combobox")).toHaveLength(1)
    expect(screen.queryByRole("button", { name: "More for Asha" })).toBeNull()
  })

  it("lets members leave, and shows them nothing else", async () => {
    const { calls } = open(member, {
      "DELETE /team/users/3": { status: 200 },
    })
    await menu("Priya", "Leave team")
    fireEvent.click(await screen.findByRole("button", { name: "Leave team" }))
    await waitFor(() => expect(openPage).toHaveBeenCalledWith("/"))
    expect(screen.queryByRole("combobox")).toBeNull()
    expect(screen.queryByRole("button", { name: "Invite user" })).toBeNull()
    expect(calls.some((call) => call.route.includes("invites"))).toBe(false)
  })

  it("sends a Solo owner to Billing to invite someone", async () => {
    open(owner, {}, { id: "solo", max_people: 1 })
    await screen.findByText(/Solo is for one person/)
    fireEvent.click(screen.getByRole("button", { name: "Invite user" }))
    expect(await screen.findByText("Billing page")).toBeTruthy()
  })

  it("asks someone to become the owner and takes it back", async () => {
    const asked = {
      member_id: 2,
      email: "ravi@example.com",
      expires_at: "2027-01-05T10:00:00Z",
      for_me: false,
      needs_payment: false,
    }
    const { sent } = open(owner, {
      "GET /team/handover": [
        { body: { request: null } },
        { body: { request: asked } },
        { body: { request: null } },
      ],
      "POST /team/handover": { status: 201 },
      "DELETE /team/handover": { status: 204 },
    })
    await menu("Ravi", "Make owner")
    fireEvent.click(await screen.findByRole("button", { name: "Send request" }))
    expect(await screen.findByText(/Waiting for ravi@example.com/)).toBeTruthy()
    expect(sent("POST /team/handover")).toEqual([{ member_id: 2 }])
    fireEvent.click(screen.getByRole("button", { name: "Cancel request" }))
    await waitFor(() => expect(screen.queryByText(/Waiting for/)).toBeNull())
  })
})
