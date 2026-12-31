import { afterEach, describe, expect, it, vi } from "vitest"
import { cleanup, fireEvent, render, screen } from "@testing-library/react"
import { MemoryRouter, useLocation } from "react-router-dom"
import NewTeamDialog from "./NewTeamDialog"

vi.mock("sonner", () => ({ toast: { success: vi.fn() } }))

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

function Path() {
  return <p>{useLocation().pathname}</p>
}

describe("NewTeamDialog", () => {
  it("previews the address and opens the one the server made", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn().mockResolvedValue(
        new Response(JSON.stringify({ id: 2, name: "R & D", slug: "r-d-2" }), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        }),
      ),
    )
    render(
      <MemoryRouter>
        <NewTeamDialog isOpen setIsOpen={() => undefined} />
        <Path />
      </MemoryRouter>,
    )

    const name = screen.getByLabelText("Team name")
    fireEvent.change(name, { target: { value: " R & D! " } })
    expect(screen.getByLabelText("Team address")).toHaveValue("r-d")

    fireEvent.click(screen.getByRole("button", { name: "Create team" }))
    expect(await screen.findByText("/r-d-2/overview")).toBeInTheDocument()
  })
})
