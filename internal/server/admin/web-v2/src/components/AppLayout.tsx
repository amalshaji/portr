import type { ReactNode } from "react";
import { useLocation, useParams } from "react-router-dom";
import {
  SidebarProvider,
  Sidebar,
  SidebarInset,
  SidebarRail,
  SidebarTrigger,
} from "@/components/ui/sidebar";
import IssueLink from "./IssueLink";

interface AppLayoutProps {
  sidebar: ReactNode;
  children: ReactNode;
}

export default function AppLayout({ sidebar, children }: AppLayoutProps) {
  const location = useLocation();
  const { team } = useParams<{ team: string }>();
  const pageName =
    [
      ["/overview", "Overview"],
      ["/connect", "Connect"],
      ["/metrics", "Metrics"],
      ["/connections", "Connections"],
      ["/reserved-domains", "Reserved domains"],
      ["/users", "Users"],
      ["/my-account", "Account & settings"],
      ["/auto-signup", "GitHub auto signup"],
    ].find(([path]) => location.pathname.endsWith(path))?.[1] ?? "Admin";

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
      <Sidebar
        variant="inset"
        collapsible="icon"
      >
        {sidebar}
        <SidebarRail />
      </Sidebar>
      <SidebarInset className="min-w-0 overflow-clip border md:my-2 md:mr-2">
        <header className="sticky top-0 z-20 flex h-14 shrink-0 items-center gap-3 border-b bg-background px-4 lg:px-6">
          <SidebarTrigger className="-ml-2 size-8 pointer-coarse:size-10" />
          <div className="flex min-w-0 flex-1 items-baseline gap-2">
            <span className="truncate text-sm text-muted-foreground max-sm:hidden">
              {team ?? "workspace"}
            </span>
            <span aria-hidden="true" className="text-input max-sm:hidden">
              /
            </span>
            <h1 className="truncate text-sm font-semibold">{pageName}</h1>
          </div>
          <IssueLink />
        </header>
        <main className="flex-1">
          <div className="mx-auto flex w-full max-w-[1120px] flex-col gap-6 p-4 sm:p-6 lg:p-8">
            {children}
          </div>
        </main>
      </SidebarInset>
    </SidebarProvider>
  );
}
