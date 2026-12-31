import type { ReactNode } from "react"
import { useLocation, useParams } from "react-router-dom"
import AppSidebar from "@/components/AppSidebar"
import IssueLink from "@/components/IssueLink"
import { SettingsMenu, SettingsSidebar } from "@/components/SettingsNav"
import TeamNotices from "@/components/TeamNotices"
import {
  SidebarInset,
  SidebarProvider,
  SidebarTrigger,
} from "@/components/ui/sidebar"
import { findPage } from "@/lib/navigation"

/** Hidden on phones, where only the page name fits. */
function Crumb({ children }: { children: ReactNode }) {
  return (
    <>
      <span className="truncate text-muted-foreground max-sm:hidden">
        {children}
      </span>
      <span aria-hidden="true" className="text-input max-sm:hidden">
        /
      </span>
    </>
  )
}

export default function AppLayout({ children }: { children: ReactNode }) {
  const { team } = useParams<{ team: string }>()
  const page = findPage(useLocation().pathname)

  return (
    <SidebarProvider
      style={
        {
          "--sidebar-width": "17rem",
          "--sidebar-width-icon": "3.75rem",
        } as React.CSSProperties
      }
      className="bg-subtle"
    >
      <AppSidebar />
      <SidebarInset className="min-w-0 overflow-clip border md:my-2 md:mr-2">
        <header className="sticky top-0 z-20 flex h-14 shrink-0 items-center gap-3 border-b bg-background px-4 lg:px-6">
          <SidebarTrigger className="-ml-2 size-8 pointer-coarse:size-10" />
          <div className="flex min-w-0 flex-1 items-baseline gap-2 text-sm">
            <Crumb>{team}</Crumb>
            {page?.inSettings && <Crumb>Settings</Crumb>}
            <h1 className="truncate font-semibold">
              {page?.label ?? "Page not found"}
            </h1>
          </div>
          <IssueLink />
        </header>
        <div className="flex flex-1">
          {page?.inSettings && <SettingsSidebar />}
          <div className="mx-auto flex w-full max-w-[1120px] min-w-0 flex-col gap-6 px-4 pt-6 pb-16 sm:px-6 lg:px-8 lg:pt-8">
            {page?.inSettings && <SettingsMenu />}
            <TeamNotices />
            {children}
          </div>
        </div>
      </SidebarInset>
    </SidebarProvider>
  )
}
