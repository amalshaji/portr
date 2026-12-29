import {
  Activity,
  ArrowUpDown,
  AtSign,
  Globe,
  Home,
  Plug,
  type LucideIcon,
} from "lucide-react"

export interface NavItem {
  label: string
  path: string
}

/** Day-to-day pages, listed in the main sidebar. */
export const mainNav: (NavItem & { icon: LucideIcon })[] = [
  { label: "Overview", path: "overview", icon: Home },
  { label: "Connect", path: "connect", icon: Plug },
  { label: "Metrics", path: "metrics", icon: Activity },
  { label: "Connections", path: "connections", icon: ArrowUpDown },
  { label: "Reserved domains", path: "reserved-domains", icon: Globe },
  { label: "Custom domains", path: "custom-domains", icon: AtSign },
]

/** What decides which settings pages someone sees. */
export interface Viewer {
  isSuperuser: boolean
  /** Owners, admins and superusers. */
  canManage: boolean
  canPay: boolean
  hosted: boolean
}

export interface NavGroup {
  label: string
  /** Without `visible`, everyone sees the page. */
  items: (NavItem & { visible?: (viewer: Viewer) => boolean })[]
}

/** Everything else lives in Settings, grouped in its own sidebar. */
const settingsNav: NavGroup[] = [
  {
    label: "Team",
    items: [
      {
        label: "General",
        path: "general",
        visible: (viewer) => viewer.canManage,
      },
      { label: "Users", path: "users" },
      {
        label: "Auto signup",
        path: "auto-signup",
        // Self-hosted servers have one list of domains for all their teams.
        visible: (viewer) =>
          viewer.hosted ? viewer.canManage : viewer.isSuperuser,
      },
      { label: "Billing", path: "billing", visible: (viewer) => viewer.canPay },
    ],
  },
  {
    label: "Tunnels",
    items: [
      { label: "Client template", path: "client-template" },
      { label: "Tunnel access", path: "tunnel-access" },
    ],
  },
  {
    label: "You",
    items: [{ label: "Your account", path: "my-account" }],
  },
  {
    label: "Server",
    items: [
      {
        label: "Teams",
        path: "teams",
        visible: (viewer) => viewer.hosted && viewer.isSuperuser,
      },
    ],
  },
]

/** The settings groups this person can open. */
export const visibleSettings = (viewer: Viewer): NavGroup[] =>
  settingsNav
    .map((group) => ({
      ...group,
      items: group.items.filter((item) => item.visible?.(viewer) ?? true),
    }))
    .filter((group) => group.items.length > 0)

/** Which page an address points at, whatever the person's role. */
export const findPage = (pathname: string) => {
  const path = pathname.split("/")[2] ?? ""
  const setting = settingsNav
    .flatMap((group) => group.items)
    .find((item) => item.path === path)
  if (setting) return { ...setting, inSettings: true }

  const page = mainNav.find((item) => item.path === path)
  return page && { ...page, inSettings: false }
}
