import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import { cleanup, fireEvent, render, screen } from "@testing-library/react"
import { MemoryRouter } from "react-router-dom"
import { useUserStore } from "@/lib/store"
import type { AuthConfig } from "@/types"
import ReportAbuse from "./ReportAbuse"

function open(answer: unknown = { status: "ok" }, status = 200) {
  const fetchMock = vi.fn((_url: string, init?: RequestInit) => {
    void init
    return Promise.resolve(new Response(JSON.stringify(answer), { status }))
  })
  vi.stubGlobal("fetch", fetchMock)
  render(
    <MemoryRouter>
      <ReportAbuse />
    </MemoryRouter>,
  )
  return fetchMock
}

const fill = (label: RegExp, value: string) =>
  fireEvent.change(screen.getByLabelText(label), { target: { value } })
const send = () =>
  fireEvent.click(screen.getByRole("button", { name: "Send report" }))

beforeEach(() =>
  useUserStore.setState({ authConfig: { hosted: true } as AuthConfig }),
)

afterEach(() => {
  cleanup()
  useUserStore.setState({ authConfig: null })
  vi.unstubAllGlobals()
})

describe("ReportAbuse", () => {
  it("sends a report without an email address", async () => {
    const fetchMock = open()
    fill(/^Address/, "https://bad.portr.space")
    fill(/What is wrong/, "It asks for bank passwords")
    send()
    expect(await screen.findByText("Report sent")).toBeInTheDocument()
    const [url, init] = fetchMock.mock.calls[0]
    expect(url).toBe("/api/v1/abuse-reports")
    expect(JSON.parse(String(init?.body))).toEqual({
      address: "https://bad.portr.space",
      details: "It asks for bank passwords",
      email: "",
    })

    fireEvent.click(
      screen.getByRole("button", { name: "Report another address" }),
    )
    expect(screen.getByLabelText(/^Address/)).toHaveValue("")
  })

  it("asks for what is missing before it sends anything", () => {
    const fetchMock = open()
    send()
    expect(screen.getByRole("alert")).toHaveTextContent("Enter the address.")
    fill(/^Address/, "bad.portr.space")
    send()
    expect(screen.getByRole("alert")).toHaveTextContent("Describe the problem.")
    expect(fetchMock).not.toHaveBeenCalled()
  })

  it.each([
    [400, "invalid_email", true],
    [503, "not_sent", false],
  ])("keeps the report after a %i", async (status, code, aboutEmail) => {
    open({ error: "From the server", code }, status)
    fill(/^Address/, "bad.portr.space")
    fill(/What is wrong/, "Phishing")
    fill(/Your email/, "nobody")
    send()
    expect(await screen.findByRole("alert")).toHaveTextContent("From the server")
    expect(
      screen.getByLabelText(/Your email/).hasAttribute("aria-invalid"),
    ).toBe(aboutEmail)
    expect(screen.getByLabelText(/What is wrong/)).toHaveValue("Phishing")
  })

  it("does not exist on a self-hosted server", () => {
    useUserStore.setState({ authConfig: { hosted: false } as AuthConfig })
    open()
    expect(screen.queryByText("Report abuse")).toBeNull()
  })
})
