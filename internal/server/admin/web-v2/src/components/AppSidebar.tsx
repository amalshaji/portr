import { useState } from "react"
import { Link, useLocation, useNavigate, useParams } from "react-router-dom"
import {
  EllipsisVertical,
  HelpCircle,
  LogOut,
  Settings,
  User,
  type LucideIcon,
} from "lucide-react"
import NewTeamDialog from "@/components/NewTeamDialog"
import PortrMark from "@/components/PortrMark"
import TeamSelector from "@/components/TeamSelector"
import ThemeToggle from "@/components/ThemeToggle"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarGroup,
  SidebarHeader,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarRail,
  SidebarSeparator,
  useSidebar,
} from "@/components/ui/sidebar"
import { useSettings } from "@/hooks/use-settings"
import { findPage, mainNav } from "@/lib/navigation"
import { useUserStore } from "@/lib/store"
import { cn } from "@/lib/utils"

const linkClass =
  "h-8 gap-2.5 px-2.5 text-muted-foreground pointer-coarse:h-10"

function NavLink({
  to,
  label,
  icon: Icon,
  isActive,
}: {
  to: string
  label: string
  icon: LucideIcon
  isActive: boolean
}) {
  const { setOpenMobile } = useSidebar()

  return (
    <SidebarMenuItem>
      <SidebarMenuButton
        asChild
        tooltip={label}
        isActive={isActive}
        className={linkClass}
      >
        <Link
          to={to}
          aria-current={isActive ? "page" : undefined}
          onClick={() => setOpenMobile(false)}
        >
          <Icon />
          <span>{label}</span>
        </Link>
      </SidebarMenuButton>
    </SidebarMenuItem>
  )
}

function AccountMenu() {
  const { team } = useParams<{ team: string }>()
  const navigate = useNavigate()
  const { setOpenMobile } = useSidebar()
  const user = useUserStore((state) => state.currentUser?.user)

  const handleLogout = async () => {
    try {
      const res = await fetch("/api/v1/auth/logout", { method: "POST" })
      if (res.ok) navigate("/")
    } catch (err) {
      console.error("Logout failed:", err)
    }
  }

  const displayName = user?.first_name
    ? `${user.first_name} ${user.last_name || ""}`.trim()
    : user?.email || "Signed in"

  return (
    <SidebarMenu>
      <SidebarMenuItem>
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <SidebarMenuButton
              size="lg"
              tooltip={user?.email || "Account"}
              className="h-11 px-2"
              aria-label={`Account, ${displayName}`}
            >
              <div className="relative flex size-7 shrink-0 items-center justify-center rounded-md bg-muted text-[11px] font-semibold">
                <span aria-hidden="true">
                  {(user?.first_name || user?.email || "?")
                    .charAt(0)
                    .toUpperCase()}
                </span>
                {user?.github_user?.github_avatar_url && (
                  <img
                    className="absolute inset-0 size-7 rounded-md border bg-muted object-cover"
                    src={user.github_user.github_avatar_url}
                    alt=""
                    onError={(event) => {
                      event.currentTarget.style.display = "none"
                    }}
                  />
                )}
              </div>
              <div className="min-w-0 flex-1 group-data-[collapsible=icon]:hidden">
                <span className="block truncate text-sm leading-4 font-medium">
                  {displayName}
                </span>
                <span className="block truncate text-xs leading-4 text-muted-foreground">
                  {user?.email || "Account"}
                </span>
              </div>
              <EllipsisVertical className="group-data-[collapsible=icon]:hidden" />
            </SidebarMenuButton>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" className="w-52">
            <DropdownMenuItem asChild className="pointer-coarse:h-10">
              <Link
                to={`/${team}/my-account`}
                onClick={() => setOpenMobile(false)}
              >
                <User />
                Your account
              </Link>
            </DropdownMenuItem>
            <DropdownMenuItem
              variant="destructive"
              className="pointer-coarse:h-10"
              onClick={handleLogout}
            >
              <LogOut />
              Log out
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </SidebarMenuItem>
    </SidebarMenu>
  )
}

export default function AppSidebar() {
  const settingsHome = useSettings()[0].items[0].path
  const { team } = useParams<{ team: string }>()
  const current = findPage(useLocation().pathname)
  const [newTeamDialogOpen, setNewTeamDialogOpen] = useState(false)

  return (
    <>
      {/* Outside the sidebar, which unmounts when it closes on a phone. */}
      <NewTeamDialog
        isOpen={newTeamDialogOpen}
        setIsOpen={setNewTeamDialogOpen}
      />
      <Sidebar variant="inset" collapsible="icon">
        <SidebarHeader className="gap-2.5 p-2.5 pb-2">
          <Link
            to={`/${team}/overview`}
            aria-label="Portr overview"
            className="flex h-9 items-center gap-2.5 rounded-md px-2 text-[15px] font-semibold tracking-tight group-data-[collapsible=icon]:justify-center group-data-[collapsible=icon]:px-0"
          >
            <PortrMark />
            <span className="group-data-[collapsible=icon]:hidden">Portr</span>
          </Link>
          <TeamSelector onNewTeam={() => setNewTeamDialogOpen(true)} />
        </SidebarHeader>

        <SidebarContent className="gap-0 px-0.5">
          <SidebarGroup className="py-1">
            <SidebarMenu>
              {mainNav.map(({ label, path, icon }) => (
                <NavLink
                  key={path}
                  to={`/${team}/${path}`}
                  label={label}
                  icon={icon}
                  isActive={current?.path === path}
                />
              ))}
            </SidebarMenu>
          </SidebarGroup>

          <SidebarSeparator className="mx-2.5 my-1 data-[orientation=horizontal]:w-auto" />

          <SidebarGroup className="py-1">
            <SidebarMenu>
              <NavLink
                to={`/${team}/${settingsHome}`}
                label="Settings"
                icon={Settings}
                isActive={current?.inSettings ?? false}
              />
            </SidebarMenu>
          </SidebarGroup>

          <SidebarGroup className="py-1.5">
            <SidebarMenu>
              <SidebarMenuItem>
                <SidebarMenuButton
                  asChild
                  tooltip="Documentation"
                  className={cn(linkClass, "h-9")}
                >
                  <a
                    href="https://portr.dev/docs"
                    target="_blank"
                    rel="noopener noreferrer"
                  >
                    <HelpCircle />
                    <span>Documentation</span>
                  </a>
                </SidebarMenuButton>
              </SidebarMenuItem>
            </SidebarMenu>
          </SidebarGroup>
        </SidebarContent>

        <SidebarFooter className="gap-2 border-t p-2.5">
          <div className="flex items-center justify-between gap-2 pl-2 text-xs text-muted-foreground group-data-[collapsible=icon]:hidden">
            Theme
            <ThemeToggle />
          </div>
          <AccountMenu />
        </SidebarFooter>
        <SidebarRail />
      </Sidebar>
    </>
  )
}
