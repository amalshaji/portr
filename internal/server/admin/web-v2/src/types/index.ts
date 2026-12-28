export interface User {
  id: string
  email: string
  first_name?: string
  last_name?: string
  is_superuser: boolean
  github_user?: {
    github_avatar_url: string
  }
}

export interface Team {
  id: number
  name: string
  slug: string
}

export interface CurrentTeamUser {
  id: number
  secret_key: string
  role: string
  user: User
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
  hosted: boolean
  email_signup_enabled: boolean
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

export interface ReservedSubdomain {
  subdomain: string
  created_at: string
  claim_status: SubdomainClaimStatus
  reserved_by: string
  can_release: boolean
}

export interface ReservedSubdomainsResponse {
  data: ReservedSubdomain[]
  count: number
  limit: number
  shared: boolean
  base_domain: string
}

export interface DashboardStats {
  activeConnections: number
  totalUsers: number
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
