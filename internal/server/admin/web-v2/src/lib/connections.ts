import type { Connection } from "@/types"

/** TCP tunnels have ports of their own, whatever port the domain is on. */
export const tcpHost = (baseDomain: string) => baseDomain.split(":")[0]

/** What to paste to reach a tunnel, or nothing when it has no address yet. */
export const publicAddress = (connection: Connection, baseDomain: string) => {
  if (!baseDomain) return ""
  if (connection.type === "tcp") {
    return connection.port ? `${tcpHost(baseDomain)}:${connection.port}` : ""
  }
  // Tunnels are served the same way as this dashboard.
  return connection.subdomain
    ? `${window.location.protocol}//${connection.subdomain}.${baseDomain}`
    : ""
}
