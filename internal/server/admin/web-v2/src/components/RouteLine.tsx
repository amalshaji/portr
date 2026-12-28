import StatusDot from "@/components/StatusDot"
import { cn } from "@/lib/utils"
import type { Connection } from "@/types"

/**
 * A public name and whether anything is running behind it. A filled dot means
 * traffic can flow through it right now, an open one means it cannot.
 */
export type RouteState = "live" | "closed" | "unbound"

const labels: Record<RouteState, string> = {
  live: "live",
  closed: "closed",
  unbound: "not running",
}

/** Maps a connection onto the state its route should show. */
export const connectionRouteState = (connection: Connection): RouteState => {
  if (connection.status === "active") return "live"
  if (connection.status === "reserved") return "unbound"
  return "closed"
}

/**
 * The public endpoint the server actually exposes: a subdomain for HTTP
 * tunnels, a port for TCP ones. HTTP connections carry no port, because the
 * local port stays on the client and is never reported.
 */
export const connectionRouteName = (connection: Connection) =>
  connection.type === "tcp"
    ? connection.port
      ? `:${connection.port}`
      : "tcp tunnel"
    : connection.subdomain || "http tunnel"

export default function RouteLine({
  name,
  state,
  className,
}: {
  /** Public name, e.g. api-dev.example.com */
  name: string
  state: RouteState
  className?: string
}) {
  return (
    <div className={cn("flex min-w-0 items-center gap-2.5", className)}>
      <StatusDot live={state === "live"} />
      <span className="truncate text-sm">{name}</span>
      <span className="sr-only">{`, ${labels[state]}`}</span>
    </div>
  )
}
