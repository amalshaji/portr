import { useState } from "react"
import { Copy, LoaderCircle, Trash2 } from "lucide-react"
import { Link } from "react-router-dom"
import { toast } from "sonner"
import StatusDot from "@/components/StatusDot"
import { Button } from "@/components/ui/button"
import type { CustomDomain } from "@/hooks/use-custom-domains"
import { errorText } from "@/lib/request"
import { copyCodeToClipboard } from "@/lib/utils"
import type { ReservedSubdomain } from "@/types"
import SubdomainSelect from "./SubdomainSelect"

const DAY_MS = 24 * 60 * 60 * 1000

/** When a domain without its record stops working. */
const stopsAt = (failingSince: string) =>
  new Date(new Date(failingSince).getTime() + DAY_MS).toLocaleString("en-GB", {
    day: "numeric",
    month: "long",
    hour: "2-digit",
    minute: "2-digit",
  })

export default function CustomDomainRow({
  team,
  domain,
  baseDomain,
  reservations,
  canManage,
  onVerify,
  onPick,
  onRemove,
}: {
  team: string
  domain: CustomDomain
  baseDomain: string
  reservations: ReservedSubdomain[]
  canManage: boolean
  onVerify: () => Promise<void>
  onPick: (subdomain: string) => Promise<void>
  onRemove: () => void
}) {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState("")
  const name = domain.domain.slice(0, -domain.zone.length - 1)
  const waiting = domain.status === "waiting"
  const failing = domain.status === "failing"
  const live =
    !waiting &&
    reservations.some(
      (one) =>
        one.subdomain === domain.subdomain && one.claim_status === "active",
    )

  let state = "Waiting for your DNS record"
  if (!waiting) {
    state = domain.subdomain
      ? `${live ? "Live now" : "Ready"}, opens ${domain.subdomain}.${baseDomain}`
      : "Opens nothing, because its subdomain was released"
  }

  const run = async (action: () => Promise<void>, done: string) => {
    setBusy(true)
    setError("")
    try {
      await action()
      toast.success(done)
    } catch (err) {
      setError(errorText(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <li className="py-3.5 pr-3 pl-5">
      <div className="flex items-center gap-3">
        {waiting ? (
          <LoaderCircle
            aria-hidden="true"
            className="-mx-1 size-4 shrink-0 animate-spin text-muted-foreground motion-reduce:animate-none"
          />
        ) : (
          <StatusDot live={live} />
        )}
        <div className="min-w-0 flex-1">
          <p className="truncate font-medium">{domain.domain}</p>
          <p className="text-sm text-muted-foreground [overflow-wrap:anywhere]">
            {state}
          </p>
        </div>
        {canManage && (
          <Button
            variant="ghost"
            size="icon"
            className="text-muted-foreground"
            aria-label={`Remove ${domain.domain}`}
            onClick={onRemove}
          >
            <Trash2 />
          </Button>
        )}
      </div>

      {canManage && !domain.subdomain && (
        <div className="mt-3 mr-2 max-w-60 sm:ml-7">
          {reservations.length === 0 ? (
            <Button variant="outline" asChild>
              <Link to={`/${team}/reserved-domains`}>Reserve a subdomain</Link>
            </Button>
          ) : (
            <SubdomainSelect
              label={`Subdomain that ${domain.domain} opens`}
              value=""
              reservations={reservations}
              disabled={busy}
              onChange={(subdomain) =>
                void run(
                  () => onPick(subdomain),
                  `${domain.domain} opens ${subdomain}`,
                )
              }
            />
          )}
        </div>
      )}

      {canManage && (waiting || failing) && (
        <div className="mt-3 mr-2 rounded-lg border bg-subtle p-4 sm:ml-7">
          <p className="text-sm">
            {failing && domain.failing_since
              ? `The DNS record is gone. Put it back before ${stopsAt(domain.failing_since)}, or the domain stops working. In the DNS of ${domain.zone}:`
              : `Add this record where you manage DNS for ${domain.zone}:`}
          </p>
          <dl className="mt-3 grid gap-3 text-sm sm:grid-cols-[90px_minmax(0,1fr)_minmax(0,2fr)]">
            {[
              ["Type", "CNAME"],
              ["Name", name],
              ["Value", domain.cname_target],
            ].map(([label, value]) => (
              <div key={label}>
                <dt className="text-muted-foreground">{label}</dt>
                <dd className="flex min-h-9 items-center font-mono text-[13px] [overflow-wrap:anywhere]">
                  {value}
                  {label !== "Type" && (
                    <Button
                      variant="ghost"
                      size="icon"
                      className="text-muted-foreground"
                      aria-label={`Copy ${label.toLowerCase()}`}
                      onClick={() => copyCodeToClipboard(value)}
                    >
                      <Copy />
                    </Button>
                  )}
                </dd>
              </div>
            ))}
          </dl>
          <div className="mt-3 flex flex-wrap items-center gap-3">
            <Button
              variant="outline"
              disabled={busy}
              onClick={() =>
                void run(onVerify, `${domain.domain} is ready, with HTTPS`)
              }
            >
              {busy && <LoaderCircle className="animate-spin" />}
              Check record
            </Button>
            {!error && (
              <p className="text-sm text-muted-foreground">
                DNS changes can take a while to show up.
              </p>
            )}
          </div>
        </div>
      )}
      {error && (
        <p role="alert" className="mt-3 mr-2 text-sm text-destructive sm:ml-7">
          {error}
        </p>
      )}
    </li>
  )
}
