/** A GitHub or Google account that someone signs in with. */
export interface Identity {
  provider: string
  name: string
  email: string
  avatar_url: string
  connected_at: string
}

export interface Identities {
  data: Identity[]
  can_disconnect: boolean
}

const names: Record<string, string> = { github: "GitHub", google: "Google" }

export const providerName = (provider = "") => names[provider] ?? "it"
