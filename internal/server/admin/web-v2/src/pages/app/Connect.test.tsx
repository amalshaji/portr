import { afterEach, describe, expect, it, vi } from "vitest"
import { cleanup, fireEvent, render, screen } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router-dom"
import Connect from "./Connect"

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe("Connect", () => {
  it("shows the install and setup commands for the team", async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        new Response(JSON.stringify({ message: "portr auth set test-token" }), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        }),
      ),
    )
    vi.stubGlobal("fetch", fetchMock)

    render(
      <MemoryRouter initialEntries={["/acme/connect"]}>
        <Routes>
          <Route path="/:team/connect" element={<Connect />} />
        </Routes>
      </MemoryRouter>,
    )

    expect(
      screen.getByText(`portr auth login --remote ${window.location.host}`),
    ).toBeInTheDocument()
    expect(screen.queryByText("portr auth set test-token")).toBeNull()
    fireEvent.click(screen.getByRole("radio", { name: "Secret key" }))
    expect(
      await screen.findByText("portr auth set test-token"),
    ).toBeInTheDocument()
    expect(
      screen.getByText("curl -sSf https://install.portr.dev | sh"),
    ).toBeInTheDocument()
    expect(screen.getByText("portr http 3000")).toBeInTheDocument()
    expect(fetchMock).toHaveBeenCalledWith(
      "/api/v1/config/setup-script",
      expect.objectContaining({ headers: { "x-team-slug": "acme" } }),
    )
  })
})
