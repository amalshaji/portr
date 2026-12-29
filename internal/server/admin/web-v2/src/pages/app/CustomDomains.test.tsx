import { afterEach, describe, expect, it, vi } from "vitest"
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router-dom"
import { useUserStore } from "@/lib/store"
import { serve } from "@/test-server"
import type { AuthConfig, CurrentTeamUser } from "@/types"
import CustomDomains from "./CustomDomains"

// jsdom does not have this, and the select calls it when it opens.
Element.prototype.scrollIntoView = vi.fn()

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  useUserStore.setState({ currentUser: null, authConfig: null })
})

const domain = {
  id: 5,
  domain: "dev.kirana.in",
  subdomain: "hooks",
  cname_target: "abc.domains.example.test",
  zone: "kirana.in",
  status: "waiting",
  failing_since: null,
}
const reserved = (names: string[]) => ({
  body: {
    data: names.map((subdomain) => ({
      subdomain,
      created_at: "2026-07-10T12:00:00Z",
      claim_status: "active",
      access: "",
    })),
    count: names.length,
    limit: 3,
    base_domain: "example.test",
  },
})

function open(
  domains: object[],
  routes: Parameters<typeof serve>[0] = {},
  { role = "admin", hosted = true } = {},
) {
  useUserStore.setState({
    authConfig: { hosted } as AuthConfig,
    currentUser: {
      role,
      user: { is_superuser: false },
    } as unknown as CurrentTeamUser,
  })
  const server = serve({
    "GET /custom-domains": { body: { data: domains } },
    "GET /reserved-subdomains/": reserved(["hooks"]),
    "GET /team/plan": { body: { plan: { id: "team", max_custom_domains: 1 } } },
    ...routes,
  })
  render(
    <MemoryRouter initialEntries={["/acme/custom-domains"]}>
      <Routes>
        <Route path="/:team/custom-domains" element={<CustomDomains />} />
      </Routes>
    </MemoryRouter>,
  )
  return server
}

describe("CustomDomains", () => {
  it("adds a domain, shows its record and checks it", async () => {
    const { sent } = open([], {
      "POST /custom-domains": { status: 201, body: domain },
      "POST /custom-domains/5/verify": [
        { status: 409, body: { message: "The CNAME record was not found" } },
        { body: { ...domain, status: "active" } },
      ],
    })
    fireEvent.change(await screen.findByLabelText("Domain"), {
      target: { value: "https://Dev.kirana.in/path" },
    })
    fireEvent.click(screen.getByRole("button", { name: "Add domain" }))
    expect(await screen.findByText("abc.domains.example.test")).toBeTruthy()
    expect(sent("POST /custom-domains")).toEqual([
      { domain: "dev.kirana.in", subdomain: "hooks" },
    ])
    // The plan has room for one.
    await waitFor(() => expect(screen.queryByLabelText("Domain")).toBeNull())

    const check = screen.getByRole("button", { name: "Check record" })
    fireEvent.click(check)
    expect(await screen.findByText(/was not found/)).toBeTruthy()
    fireEvent.click(check)
    expect(
      await screen.findByText("Live now, opens hooks.example.test"),
    ).toBeTruthy()
    expect(screen.queryByText("abc.domains.example.test")).toBeNull()
  })

  it("asks for a reserved subdomain first", async () => {
    open([], { "GET /reserved-subdomains/": reserved([]) })
    expect(
      (
        await screen.findByRole("link", { name: "Reserve a subdomain" })
      ).getAttribute("href"),
    ).toBe("/acme/reserved-domains")
  })

  it("leads to Reserved domains when no subdomain is left to pick", async () => {
    open([{ ...domain, status: "active", subdomain: "" }], {
      "GET /reserved-subdomains/": reserved([]),
    })
    expect(
      await screen.findByRole("link", { name: "Reserve a subdomain" }),
    ).toBeTruthy()
    expect(screen.queryByRole("combobox")).toBeNull()
  })

  it("names the record as the registered domain's DNS needs it", async () => {
    open([
      { ...domain, domain: "dev.app.kirana.co.in", zone: "kirana.co.in" },
    ])
    expect(await screen.findByText("dev.app")).toBeTruthy()
    expect(screen.getByText(/manage DNS for kirana.co.in:/)).toBeTruthy()
  })

  it("shows until when a domain without its record works", async () => {
    open([
      { ...domain, status: "failing", failing_since: "2026-12-29T10:00:00Z" },
    ])
    expect(await screen.findByText(/The DNS record is gone/)).toBeTruthy()
    expect(screen.getByText(/30 December/)).toBeTruthy()
  })

  it("picks another subdomain and removes the domain", async () => {
    const { sent, calls } = open(
      [{ ...domain, status: "active", subdomain: "" }],
      {
        "PATCH /custom-domains/5": { body: { ...domain, status: "active" } },
        "DELETE /custom-domains/5": { status: 204 },
      },
    )
    fireEvent.keyDown(await screen.findByRole("combobox"), { key: "Enter" })
    fireEvent.click(await screen.findByRole("option", { name: "hooks" }))
    expect(await screen.findByText(/opens hooks.example.test/)).toBeTruthy()
    expect(sent("PATCH /custom-domains/5")).toEqual([{ subdomain: "hooks" }])

    fireEvent.click(
      screen.getByRole("button", { name: "Remove dev.kirana.in" }),
    )
    fireEvent.click(await screen.findByRole("button", { name: "Remove" }))
    expect(await screen.findByText("No custom domain yet.")).toBeTruthy()
    expect(JSON.stringify(calls)).toContain("DELETE")
  })

  it("lets members only look", async () => {
    open([domain], {}, { role: "member" })
    expect(await screen.findByText("dev.kirana.in")).toBeTruthy()
    expect(screen.queryAllByRole("button")).toHaveLength(0)
    expect(screen.queryByText("abc.domains.example.test")).toBeNull()
  })

  it("has no limit on self-hosted servers", async () => {
    open([domain], {}, { hosted: false })
    expect(await screen.findByLabelText("Domain")).toBeTruthy()
    expect(screen.getByRole("link", { name: "a one-time setup" })).toBeTruthy()
  })
})
