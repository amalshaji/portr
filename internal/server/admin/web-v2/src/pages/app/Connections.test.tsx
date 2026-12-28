import { afterEach, describe, expect, it, vi } from "vitest"
import { cleanup, render, screen } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router-dom"
import Connections from "./Connections"

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

const connection = {
  id: 1,
  type: "http",
  port: null,
  subdomain: "api-dev",
  created_at: "2026-07-10T12:00:00Z",
  started_at: "2026-07-10T12:00:00Z",
  closed_at: null,
  status: "active",
  created_by: { user: { email: "ada@example.com" } },
}

function renderPage(data: unknown[]) {
  vi.stubGlobal(
    "fetch",
    vi.fn(() =>
      Promise.resolve(
        new Response(
          JSON.stringify({
            data,
            count: data.length,
            base_domain: "example.test:8001",
          }),
          { status: 200, headers: { "Content-Type": "application/json" } },
        ),
      ),
    ),
  )
  render(
    <MemoryRouter initialEntries={["/acme/connections"]}>
      <Routes>
        <Route path="/:team/connections" element={<Connections />} />
      </Routes>
    </MemoryRouter>,
  )
}

describe("Connections", () => {
  it("shows the full public address of each tunnel", async () => {
    renderPage([
      connection,
      {
        ...connection,
        id: 2,
        type: "tcp",
        port: 30001,
        subdomain: "",
        status: "closed",
        closed_at: "2026-07-10T12:05:00Z",
      },
    ])

    const live = await screen.findByRole("row", { name: /api-dev/ })
    expect(live).toHaveTextContent("api-dev.example.test:8001")
    expect(live).toHaveTextContent("Live")

    const closed = screen.getByRole("row", { name: /30001/ })
    expect(closed).toHaveTextContent("example.test:30001")
    expect(closed).toHaveTextContent("5m 0s")
  })

  it("points a new team at the setup page", async () => {
    renderPage([])

    expect(
      await screen.findByRole("link", { name: "Set up the client" }),
    ).toHaveAttribute("href", "/acme/connect")
  })
})
