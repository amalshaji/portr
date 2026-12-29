import type { Connection } from "@/types"

/**
 * Where a tunnel is reached from outside, with the part every tunnel shares
 * dimmed: name.example.com for HTTP and example.com:30001 for TCP.
 */
export default function ConnectionAddress({
  connection,
  baseDomain,
}: {
  connection: Connection
  baseDomain: string
}) {
  if (connection.type === "tcp") {
    if (!connection.port) return "TCP tunnel"
    // TCP tunnels have ports of their own, whatever port the domain is on.
    const host = baseDomain.split(":")[0]
    return (
      <>
        <span className="text-muted-foreground">{host}:</span>
        {connection.port}
      </>
    )
  }

  if (!connection.subdomain) return "HTTP tunnel"
  return (
    <>
      {connection.subdomain}
      {baseDomain && (
        <span className="text-muted-foreground">.{baseDomain}</span>
      )}
    </>
  )
}
