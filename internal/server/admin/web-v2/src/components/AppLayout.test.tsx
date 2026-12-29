import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import { cleanup, render, screen, within } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router-dom"
import AppLayout from "@/components/AppLayout"
import { useUserStore } from "@/lib/store"
import type { AuthConfig } from "@/types"

beforeEach(() => {
  vi.stubGlobal(
    "fetch",
    vi.fn(() => Promise.resolve(new Response("[]", { status: 200 }))),
  )
  vi.stubGlobal("matchMedia", () => ({
    matches: false,
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
  }))
})

afterEach(() => {
  cleanup()
  useUserStore.setState({ currentUser: null, authConfig: null })
  vi.unstubAllGlobals()
})

function renderAt(
  path: string,
  isSuperuser = false,
  role = isSuperuser ? "admin" : "member",
) {
  useUserStore.setState({
    currentUser: {
      id: 1,
      secret_key: "key",
      role,
      user: { id: "1", email: "ada@example.com", is_superuser: isSuperuser },
    },
  })
  render(
    <MemoryRouter initialEntries={[path]}>
      <Routes>
        <Route path="/:team/*" element={<AppLayout>content</AppLayout>} />
      </Routes>
    </MemoryRouter>,
  )
}

const settingsLinks = () =>
  within(screen.getByRole("navigation", { name: "Settings" }))
    .getAllByRole("link")
    .map((link) => link.getAttribute("href"))

describe("AppLayout", () => {
  it("lists every settings page for a superuser", () => {
    renderAt("/acme/users", true)

    expect(settingsLinks()).toEqual([
      "/acme/general",
      "/acme/users",
      "/acme/auto-signup",
      "/acme/client-template",
      "/acme/tunnel-access",
      "/acme/my-account",
    ])
  })

  it("hides auto signup from everyone else", () => {
    renderAt("/acme/users")

    expect(settingsLinks()).toEqual([
      "/acme/users",
      "/acme/client-template",
      "/acme/tunnel-access",
      "/acme/my-account",
    ])
  })

  it("shows billing only to owners on servers that take payments", () => {
    useUserStore.setState({
      authConfig: { billing_enabled: true } as AuthConfig,
    })
    renderAt("/acme/users")
    expect(settingsLinks()).not.toContain("/acme/billing")

    cleanup()
    renderAt("/acme/users", false, "owner")
    expect(settingsLinks()).toContain("/acme/billing")

    cleanup()
    useUserStore.setState({ authConfig: null })
    renderAt("/acme/users", false, "owner")
    expect(settingsLinks()).not.toContain("/acme/billing")
  })

  it("shows every team only to staff on hosted servers", () => {
    renderAt("/acme/users", true)
    expect(settingsLinks()).not.toContain("/acme/teams")

    cleanup()
    useUserStore.setState({ authConfig: { hosted: true } as AuthConfig })
    renderAt("/acme/users", true)
    expect(settingsLinks()).toContain("/acme/teams")

    cleanup()
    renderAt("/acme/users", false, "owner")
    expect(settingsLinks()).not.toContain("/acme/teams")
    expect(screen.queryByText("Server")).toBeNull()
  })

  it("shows auto signup to a team's admins on hosted servers", () => {
    useUserStore.setState({ authConfig: { hosted: true } as AuthConfig })
    renderAt("/acme/users", false, "admin")
    expect(settingsLinks()).toContain("/acme/auto-signup")

    cleanup()
    renderAt("/acme/users", false, "member")
    expect(settingsLinks()).not.toContain("/acme/auto-signup")
  })

  it("marks both the settings page and Settings as current", () => {
    renderAt("/acme/client-template")

    expect(
      screen.getByRole("heading", { name: "Client template" }),
    ).toBeInTheDocument()
    expect(
      screen.getByRole("link", { name: "Client template" }),
    ).toHaveAttribute("aria-current", "page")
    expect(screen.getByRole("link", { name: "Settings" })).toHaveAttribute(
      "aria-current",
      "page",
    )
  })

  it("shows no settings sidebar on day-to-day pages", () => {
    renderAt("/acme/connections", true)

    expect(
      screen.queryByRole("navigation", { name: "Settings" }),
    ).not.toBeInTheDocument()
    expect(screen.getByRole("link", { name: "Connections" })).toHaveAttribute(
      "aria-current",
      "page",
    )
  })
})
