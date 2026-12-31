import { afterEach, describe, expect, it, vi } from "vitest"
import { cleanup, fireEvent, render, screen } from "@testing-library/react"
import { MemoryRouter, Route, Routes } from "react-router-dom"
import { useUserStore } from "@/lib/store"
import type { AuthConfig, CurrentTeamUser, TeamPlan } from "@/types"
import Overview from "./Overview"

afterEach(() => {
  cleanup()
  useUserStore.setState(useUserStore.getInitialState())
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

function renderPage() {
  return render(
    <MemoryRouter initialEntries={["/acme/overview"]}>
      <Routes>
        <Route path="/:team/overview" element={<Overview />} />
      </Routes>
    </MemoryRouter>,
  )
}

/** Overview calls three endpoints; route by URL so each test can describe the
 *  server state it cares about. */
function stubFetch({
  setupScript = "portr auth set test-token",
  setupStatus = 200,
  connections = [] as unknown[],
  count = 0,
}) {
  vi.stubGlobal(
    "fetch",
    vi.fn((input: RequestInfo | URL) => {
      const url = String(input)

      if (url.includes("/config/setup-script")) {
        return Promise.resolve(
          setupStatus === 200
            ? new Response(JSON.stringify({ message: setupScript }), {
                status: 200,
                headers: { "Content-Type": "application/json" },
              })
            : new Response(null, { status: setupStatus }),
        )
      }

      if (url.includes("/connections/")) {
        return Promise.resolve(
          new Response(JSON.stringify({
            data: connections,
            count,
            base_domain: "example.test:8001",
          }), {
            status: 200,
            headers: { "Content-Type": "application/json" },
          }),
        )
      }

      return Promise.resolve(
        new Response(
          JSON.stringify({
            team_stats: { active_connections: 1, team_members: 4 },
          }),
          { status: 200, headers: { "Content-Type": "application/json" } },
        ),
      )
    }),
  )
}

// The server records a port only for TCP tunnels; HTTP connections carry a
// subdomain and no port at all.
const httpConnection = {
  id: 1,
  type: "http",
  port: null,
  subdomain: "api-dev",
  created_at: new Date().toISOString(),
  started_at: new Date().toISOString(),
  closed_at: null,
  status: "active",
  created_by: { user: { email: "ada@example.com" } },
}

const tcpConnection = {
  ...httpConnection,
  id: 2,
  type: "tcp",
  port: 5432,
  subdomain: "",
}

describe("Overview", () => {
  it("lets operators choose their install method on first run", async () => {
    stubFetch({ count: 0 })

    renderPage()

    expect(
      await screen.findByRole("heading", { name: "Bring your first tunnel online" }),
    ).toBeInTheDocument()
    expect(
      screen.getByText("curl -sSf https://install.portr.dev | sh"),
    ).toBeInTheDocument()

    fireEvent.click(screen.getByRole("radio", { name: "Homebrew" }))

    expect(
      screen.getByText("brew install amalshaji/taps/portr"),
    ).toBeInTheDocument()
    expect(screen.getByRole("radio", { name: "Homebrew" })).toBeChecked()
  })

  it("offers recovery when the setup command cannot be loaded", async () => {
    stubFetch({ setupStatus: 503, count: 0 })

    renderPage()

    fireEvent.click(await screen.findByRole("radio", { name: "Secret key" }))
    expect(
      await screen.findByText("Setup command unavailable"),
    ).toBeInTheDocument()
    expect(
      screen.getByRole("button", { name: "Retry setup command" }),
    ).toBeInTheDocument()
  })

  it("shows what is running once the team has connected", async () => {
    stubFetch({ connections: [httpConnection, tcpConnection], count: 12 })

    renderPage()

    expect(
      await screen.findByRole("heading", { name: "Live now" }),
    ).toBeInTheDocument()
    const [http, tcp] = screen
      .getAllByRole("listitem")
      .map((item) => item.textContent)
    expect(http).toBe("api-dev.example.test:8001ada@example.com, just now")
    expect(tcp).toBe("example.test:5432ada@example.com, just now")
    expect(
      screen.getByRole("button", {
        name: "Copy http://api-dev.example.test:8001",
      }),
    ).toBeInTheDocument()

    // Setup for more machines lives on its own page, so the credential is
    // not fetched here.
    expect(fetch).not.toHaveBeenCalledWith(
      "/api/v1/config/setup-script",
      expect.anything(),
    )
    expect(
      screen.queryByText("curl -sSf https://install.portr.dev | sh"),
    ).not.toBeInTheDocument()
    expect(
      screen.getByRole("link", { name: /Connect another machine/ }),
    ).toHaveAttribute("href", "/acme/connect")
  })

  it("notices the first tunnel without a reload", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    stubFetch({ count: 0 })
    renderPage()
    expect(
      await screen.findByText("Waiting for your first tunnel"),
    ).toBeInTheDocument()

    stubFetch({ connections: [httpConnection], count: 1 })
    await vi.advanceTimersByTimeAsync(5000)

    expect(
      await screen.findByRole("heading", { name: "1 tunnel running" }),
    ).toBeInTheDocument()
    vi.useRealTimers()
  })

  it.each([true, false])(
    "says that tunnels are paused, unless the team is suspended: %s",
    async (suspended) => {
      const plan = {
        plan: { id: "team", name: "Team" },
        suspended,
        overdue: false,
        pauses_at: null,
        data: { used: 5, limit: 5, period_end: "2027-01-18T00:00:00Z" },
      } as TeamPlan
      stubFetch({ connections: [], count: 12 })
      useUserStore.setState({
        authConfig: { hosted: true } as AuthConfig,
        currentUser: {
          role: "owner",
          team: { id: 1, name: "Acme", slug: "acme", suspended },
        } as CurrentTeamUser,
        teamPlan: { team: "acme", plan },
      })
      // The plan is known already and doesn't change.
      const others = fetch
      vi.stubGlobal(
        "fetch",
        vi.fn((input: RequestInfo | URL, init?: RequestInit) =>
          String(input).includes("/team/plan")
            ? Promise.resolve(Response.json(plan))
            : others(input, init),
        ),
      )
      renderPage()

      const title = suspended
        ? "1 tunnel running"
        : "Tunnels are paused"
      expect(
        await screen.findByRole("heading", { name: title }),
      ).toBeInTheDocument()
      expect(screen.queryAllByText(/start again on/)).toHaveLength(
        suspended ? 0 : 1,
      )
    },
  )
})
