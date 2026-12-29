import { afterEach, describe, expect, it, vi } from "vitest"
import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  within,
} from "@testing-library/react"
import { MemoryRouter } from "react-router-dom"
import TeamNotices from "@/components/TeamNotices"
import { useUserStore } from "@/lib/store"
import type { AuthConfig } from "@/types"
import TeamsPage from "./TeamsPage"

const acme = { id: 1, name: "Acme", slug: "acme" }
const globex = {
  id: 2,
  name: "Globex",
  slug: "globex",
  suspended_at: "2026-12-29T00:00:00Z",
  suspended_reason: "phishing",
}
const notice = "This team is suspended"

function open(isStaff = true) {
  const fetchMock = vi.fn((url: string, init?: RequestInit) => {
    const reply = (body: unknown) =>
      Promise.resolve(new Response(JSON.stringify(body), { status: 200 }))
    if (!init?.body) return reply([acme, globex])
    const { slug, reason } = JSON.parse(String(init.body))
    const team = { ...(slug === "acme" ? acme : globex) }
    return reply(
      url.endsWith("/suspend")
        ? { ...team, suspended_at: globex.suspended_at, suspended_reason: reason }
        : { ...team, suspended_at: undefined, suspended_reason: undefined },
    )
  })
  vi.stubGlobal("fetch", fetchMock)
  useUserStore.setState({
    currentUser: {
      id: 1,
      secret_key: "key",
      role: "owner",
      user: { id: "1", email: "ada@example.com", is_superuser: isStaff },
      team: acme,
    },
  })
  render(
    <MemoryRouter>
      <TeamNotices />
      <TeamsPage />
    </MemoryRouter>,
  )
  return fetchMock
}

const rows = async () => {
  await screen.findByText("Acme")
  return screen.getAllByRole("row").slice(1)
}
const choose = async (team: string, item: string) => {
  fireEvent.keyDown(
    await screen.findByRole("button", { name: `More for ${team}` }),
    { key: "Enter" },
  )
  fireEvent.click(await screen.findByRole("menuitem", { name: item }))
}

afterEach(() => {
  cleanup()
  useUserStore.setState({ currentUser: null, authConfig: null })
  vi.unstubAllGlobals()
})

describe("TeamsPage", () => {
  it("lists suspended teams first, and finds a team by its address", async () => {
    open()
    const [first, second] = await rows()
    expect(first).toHaveTextContent("Globex")
    expect(first).toHaveTextContent("Reason: phishing")
    expect(second).toHaveTextContent("Active")

    fireEvent.change(screen.getByLabelText("Search teams"), {
      target: { value: "ACM" },
    })
    expect(await rows()).toHaveLength(1)
    fireEvent.change(screen.getByLabelText("Search teams"), {
      target: { value: "nothing" },
    })
    expect(screen.getByText(/No team matches/)).toBeInTheDocument()
  })

  it("suspends a team only with a reason", async () => {
    const fetchMock = open()
    await choose("Acme", "Suspend team")
    const dialog = within(await screen.findByRole("dialog"))
    fireEvent.click(dialog.getByRole("button", { name: "Suspend team" }))
    expect(dialog.getByRole("alert")).toHaveTextContent("Write down why.")
    expect(fetchMock).toHaveBeenCalledTimes(1)
    expect(screen.queryByText(notice)).toBeNull()

    fireEvent.change(dialog.getByLabelText("Reason"), {
      target: { value: " malware " },
    })
    fireEvent.click(dialog.getByRole("button", { name: "Suspend team" }))
    expect(await screen.findByText("Reason: malware")).toBeInTheDocument()
    expect(screen.getByText(notice)).toBeInTheDocument()
    expect(screen.getByRole("status")).toHaveTextContent(
      "deleted. Contact support to find out why.",
    )
    act(() =>
      useUserStore.setState({
        authConfig: { support_email: "help@example.com" } as AuthConfig,
      }),
    )
    expect(
      screen.getByRole("link", { name: "help@example.com" }),
    ).toHaveAttribute("href", "mailto:help@example.com")
    expect(screen.getByRole("status")).toHaveTextContent(
      "deleted. Write to help@example.com to find out why.",
    )
    expect(fetchMock.mock.calls[1][0]).toBe("/api/v1/team/suspend")
    expect(JSON.parse(String(fetchMock.mock.calls[1][1]?.body))).toEqual({
      slug: "acme",
      reason: "malware",
    })
  })

  it("lifts a suspension after asking", async () => {
    const fetchMock = open()
    await choose("Globex", "Lift the suspension")
    const dialog = within(await screen.findByRole("alertdialog"))
    expect(fetchMock).toHaveBeenCalledTimes(1)
    fireEvent.click(dialog.getByRole("button", { name: "Lift the suspension" }))
    await vi.waitFor(() => expect(screen.queryByText("Suspended")).toBeNull())
    expect(fetchMock.mock.calls[1][0]).toBe("/api/v1/team/unsuspend")
  })

  it("shows nothing to other people", () => {
    const fetchMock = open(false)
    expect(screen.queryByText("Acme")).toBeNull()
    expect(fetchMock).not.toHaveBeenCalled()
  })
})
