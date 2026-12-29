/** What `portr auth login` puts in the address of the page. */
export interface LoginRequest {
  port: number
  state: string
  challenge: string
  computer: string
}

/** Reads the address, or returns null when a part is missing or wrong. */
export function readLoginRequest(search: string): LoginRequest | null {
  const query = new URLSearchParams(search)
  const port = Number(query.get("port"))
  const state = query.get("state") ?? ""
  const challenge = query.get("challenge") ?? ""
  if (
    !Number.isInteger(port) ||
    port < 1024 ||
    port > 65535 ||
    !/^[A-Za-z0-9_-]{16,128}$/.test(state) ||
    !/^[0-9a-f]{64}$/.test(challenge)
  ) {
    return null
  }
  const computer = (query.get("name") ?? "").trim().slice(0, 100)
  return { port, state, challenge, computer: computer || "Unknown" }
}

// The browser goes to the command line and back in between, so the team is
// kept in this tab.
const teamKey = "portr-cli-login-team"

export interface ConnectedTeam {
  name: string
  slug: string
}

export const rememberTeam = (team: ConnectedTeam) =>
  sessionStorage.setItem(
    teamKey,
    JSON.stringify({ name: team.name, slug: team.slug }),
  )

export function rememberedTeam(): ConnectedTeam | null {
  try {
    const team = JSON.parse(sessionStorage.getItem(teamKey) ?? "null")
    return team?.slug ? team : null
  } catch {
    return null
  }
}
