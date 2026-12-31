import { afterEach, expect, it, vi } from "vitest"
import { cleanup, render, screen, waitFor } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router-dom"
import { SidebarProvider } from "@/components/ui/sidebar"
import { serve } from "@/test-server"
import TeamSelector from "./TeamSelector"

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

it("survives a person without any team", async () => {
  vi.stubGlobal("matchMedia", () => ({
    matches: false,
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
  }))
  const { calls } = serve({ "GET /user/me/teams": { body: null } })
  render(
    <MemoryRouter initialEntries={["/acme/overview"]}>
      <SidebarProvider>
        <Routes>
          <Route path="/:team/*" element={<TeamSelector onNewTeam={vi.fn()} />} />
        </Routes>
      </SidebarProvider>
    </MemoryRouter>,
  )
  await waitFor(() => expect(calls.length).toBeGreaterThan(0))
  // Long enough for the answer to be read and shown.
  await new Promise((done) => setTimeout(done, 20))
  expect(screen.getByRole("combobox")).toBeTruthy()
})
