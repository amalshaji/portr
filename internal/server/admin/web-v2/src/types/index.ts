export interface User {
  id: string
  email: string
  first_name?: string
  last_name?: string
  is_superuser: boolean
  has_password?: boolean
  github_user?: {
    github_avatar_url: string
  }
}

export interface Team {
  id: number
  name: string
  slug: string
  /** Its tunnels cannot open until staff lift the suspension. */
  suspended?: boolean
}

/** What staff see about a team. */
export interface StaffTeam {
  id: number
  name: string
  slug: string
  suspended_at?: string
  suspended_reason?: string
}

export interface CurrentTeamUser {
  id: number
  secret_key: string
  role: string
  user: User
  team?: Team
}

export interface TeamUser {
  id: number
  created_at: string
  updated_at: string | null
  deleted_at: string | null
  team: Team
  user: User
  role: "owner" | "admin" | "member"
}

/** An emailed invite that nobody has accepted yet. */
export interface TeamInvite {
  id: number
  email: string
  role: "admin" | "member"
  expired: boolean
}

export interface AutoSignupSettings {
  github_auth_enabled: boolean
  auto_signup_enabled: boolean
  auto_signup_domains: AutoSignupDomain[]
}

export interface AutoSignupDomain {
  id?: number
  domain: string
  team_id: number | null
  team?: Team
}

export interface AuthConfig {
  is_first_signup: boolean
  github_auth_enabled: boolean
  google_auth_enabled: boolean
  password_enabled: boolean
  /** One server for many teams, where anyone can sign up. */
  hosted: boolean
  /** Only true on hosted servers that take payments. */
  billing_enabled: boolean
  /** The cheapest plan's monthly price in paise, or 0. */
  lowest_price: number
  /** Where customers write. Empty when the server has no address for it. */
  support_email?: string
}

export type ConnectionStatus = "reserved" | "active" | "closed"
export type ConnectionType = "http" | "tcp"

export interface Connection {
  id: number
  type: ConnectionType
  port: number
  subdomain: string
  created_at: string
  started_at: string | null
  closed_at: string | null
  status: ConnectionStatus
  created_by: TeamUser
}

export type SubdomainClaimStatus = "idle" | "starting" | "active"

/** Who can open an HTTP tunnel: anyone, or people in the team. */
export type TunnelAccess = "public" | "team"

export interface ReservedSubdomain {
  subdomain: string
  created_at: string
  claim_status: SubdomainClaimStatus
  /** Only set when the team shares its names, and empty once they have left. */
  reserved_by: string
  can_release: boolean
  /** Its own rule. Empty follows the team's. */
  access: TunnelAccess | ""
}

export interface ReservedSubdomainsResponse {
  data: ReservedSubdomain[]
  count: number
  limit: number
  /** On hosted servers the names belong to the team, without a plan limit. */
  shared: boolean
  base_domain: string
}

export interface ChartDataPoint {
  timestamp: string
  value: number
}

export interface ChartData {
  memory_usage: ChartDataPoint[]
  cpu_usage: ChartDataPoint[]
  latest?: {
    memory_usage: number
    cpu_usage: number
    timestamp: string
  }
}

export interface SystemStats {
  memoryUsedMB: number
  memoryTotalMB: number
  systemMemoryUsedGB: number
  systemMemoryTotalGB: number
  systemMemoryUsagePercent: number
  cpuUsagePercent: number
  numCpu: number
  goroutines: number
  hostname: string
  os: string
  architecture: string
  server_start_time?: string
}

export interface ClientTemplate {
  template: string
  updated_at: string | null
}

export interface TeamPlan {
  /** Null while the team has no plan. */
  plan: {
    id: string
    name: string
    max_people: number
    max_http_tunnels: number
    max_tcp_tunnels: number
    max_custom_domains: number
    max_data_gb: number
  } | null
  /** From staff rather than from a payment. */
  given: boolean
  until: string | null
  suspended: boolean
  /** A payment failed. Tunnels pause at `pauses_at`, which can be over. */
  overdue: boolean
  pauses_at: string | null
  /** Null without a plan. In bytes. */
  data: {
    used: number
    limit: number
    period_start: string
    period_end: string
  } | null
}
