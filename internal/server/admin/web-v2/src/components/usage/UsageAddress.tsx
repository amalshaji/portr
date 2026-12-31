/** An address as the server counts it: a subdomain, a full domain or TCP. */
export default function UsageAddress({
  address,
  baseDomain,
  suffixClass,
}: {
  address: string
  baseDomain: string
  suffixClass?: string
}) {
  if (!address) return "TCP tunnels"
  if (address.includes(".") || !baseDomain) return address
  return (
    <>
      {address}
      <span className={`font-normal text-muted-foreground ${suffixClass ?? ""}`}>
        .{baseDomain}
      </span>
    </>
  )
}
