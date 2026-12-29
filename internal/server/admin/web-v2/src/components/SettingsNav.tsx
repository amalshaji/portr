import { Link, useLocation, useNavigate, useParams } from "react-router-dom"
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectLabel,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import {
  Sidebar,
  SidebarGroup,
  SidebarGroupLabel,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
} from "@/components/ui/sidebar"
import { findPage, visibleSettings } from "@/lib/navigation"
import { useCanManage, useUserStore } from "@/lib/store"

function useSettings() {
  const isSuperuser = useUserStore(
    (state) => state.currentUser?.user.is_superuser ?? false,
  )
  const canManage = useCanManage()
  const canPay = useUserStore(
    (state) => Boolean(state.authConfig?.billing_enabled) &&
      state.currentUser?.role === "owner",
  )
  const hosted = useUserStore((state) => state.authConfig?.hosted ?? false)
  return visibleSettings({ isSuperuser, canManage, canPay, hosted })
}

/** The second sidebar, beside the main one, which stays as the person left it. */
export function SettingsSidebar() {
  const { team } = useParams<{ team: string }>()
  const current = findPage(useLocation().pathname)?.path

  return (
    <Sidebar
      collapsible="none"
      className="sticky top-14 hidden h-[calc(100dvh-4.5rem)] w-52 shrink-0 border-r bg-transparent lg:flex"
    >
      <nav aria-label="Settings" className="overflow-y-auto p-2.5 pt-4">
        {useSettings().map((group) => (
          <SidebarGroup key={group.label} className="p-0 pb-4">
            <SidebarGroupLabel className="h-7 px-2.5 font-normal text-muted-foreground">
              {group.label}
            </SidebarGroupLabel>
            <SidebarMenu>
              {group.items.map((item) => (
                <SidebarMenuItem key={item.path}>
                  <SidebarMenuButton
                    asChild
                    isActive={current === item.path}
                    className="px-2.5 text-muted-foreground pointer-coarse:h-10"
                  >
                    <Link
                      to={`/${team}/${item.path}`}
                      aria-current={current === item.path ? "page" : undefined}
                    >
                      {item.label}
                    </Link>
                  </SidebarMenuButton>
                </SidebarMenuItem>
              ))}
            </SidebarMenu>
          </SidebarGroup>
        ))}
      </nav>
    </Sidebar>
  )
}

/** Small screens have no room for a second sidebar, so the same list is a menu. */
export function SettingsMenu() {
  const { team } = useParams<{ team: string }>()
  const navigate = useNavigate()
  const current = findPage(useLocation().pathname)?.path

  return (
    <div className="lg:hidden">
      <Select
        value={current}
        onValueChange={(path) => navigate(`/${team}/${path}`)}
      >
        <SelectTrigger aria-label="Settings section" className="w-full">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {useSettings().map((group) => (
            <SelectGroup key={group.label}>
              <SelectLabel>{group.label}</SelectLabel>
              {group.items.map((item) => (
                <SelectItem key={item.path} value={item.path}>
                  {item.label}
                </SelectItem>
              ))}
            </SelectGroup>
          ))}
        </SelectContent>
      </Select>
    </div>
  )
}
