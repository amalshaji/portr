import {
  Activity,
  ArrowUpDown,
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
]

export interface NavGroup {
  label: string
  items: (NavItem & {
    superuserOnly?: boolean
    billingOnly?: boolean
    /** For the people who run a hosted server. */
    hostedStaffOnly?: boolean
  })[]
}

/** Everything else lives in Settings, grouped in its own sidebar. */
const settingsNav: NavGroup[] = [
  {
    label: "Team",
    items: [
      { label: "Users", path: "users" },
      { label: "Auto signup", path: "auto-signup", superuserOnly: true },
      { label: "Billing", path: "billing", billingOnly: true },
    ],
  },
  {
    label: "Tunnels",
    items: [{ label: "Client template", path: "client-template" }],
  },
  {
    label: "You",
    items: [{ label: "Your account", path: "my-account" }],
  },
  {
    label: "Server",
    items: [{ label: "Teams", path: "teams", hostedStaffOnly: true }],
  },
]

export const settingsHome = settingsNav[0].items[0].path

/** The settings groups this person can open. */
export const visibleSettings = ({
  isSuperuser,
  canPay,
  hosted,
}: {
  isSuperuser: boolean
  canPay: boolean
  hosted: boolean
}): NavGroup[] =>
  settingsNav
    .map((group) => ({
      ...group,
      items: group.items.filter(
        (item) =>
          (isSuperuser || !item.superuserOnly) &&
          (canPay || !item.billingOnly) &&
          ((hosted && isSuperuser) || !item.hostedStaffOnly),
      ),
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
