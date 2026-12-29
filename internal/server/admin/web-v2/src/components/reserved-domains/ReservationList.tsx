import { AlertCircle, Trash2 } from "lucide-react"
import Panel from "@/components/Panel"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import StatusDot from "@/components/StatusDot"
import type { ReservedSubdomain, SubdomainClaimStatus } from "@/types"

interface ReservationListProps {
  reservations: ReservedSubdomain[]
  baseDomain: string
  /** Whether the names belong to the whole team. */
  shared: boolean
  loading: boolean
  loadError: string
  onRetry: () => void
  onRelease: (reservation: ReservedSubdomain) => void
}

const dateFormatter = new Intl.DateTimeFormat(undefined, {
  day: "numeric",
  month: "short",
  year: "numeric",
})

const statusLabels: Record<SubdomainClaimStatus, string> = {
  active: "Live now",
  starting: "Starting",
  idle: "Not running",
}

export function ReservationList({
  reservations,
  baseDomain,
  shared,
  loading,
  loadError,
  onRetry,
  onRelease,
}: ReservationListProps) {
  return (
    <Panel
      title={shared ? "Your team’s reserved domains" : "Your reserved domains"}
      action={
        shared &&
        reservations.length > 0 && (
          <span className="text-sm text-muted-foreground tabular-nums">
            {reservations.length} reserved
          </span>
        )
      }
      flush
    >
      {loading ? (
        <div className="divide-y">
          {[0, 1].map((item) => (
            <div key={item} className="flex items-center gap-4 px-5 py-4">
              <Skeleton className="h-4 w-44" />
              <Skeleton className="ml-auto h-4 w-20" />
            </div>
          ))}
        </div>
      ) : loadError ? (
        <div className="flex flex-col items-center gap-3 px-5 py-10 text-center">
          <AlertCircle className="size-5 text-destructive" />
          <p className="text-sm text-muted-foreground">{loadError}</p>
          <Button variant="outline" onClick={onRetry}>
            Try again
          </Button>
        </div>
      ) : reservations.length === 0 ? (
        <p className="px-6 py-12 text-center text-muted-foreground">
          No reserved domains yet. Reserve a name above to keep it between
          tunnel runs.
        </p>
      ) : (
        <ul className="divide-y">
          {reservations.map((reservation) => (
            <li
              key={reservation.subdomain}
              className="flex items-center gap-3 py-2.5 pr-3 pl-5"
            >
              <StatusDot live={reservation.claim_status === "active"} />
              <div className="min-w-0 flex-1">
                <p className="truncate font-medium">
                  {reservation.subdomain}
                  <span className="font-normal text-muted-foreground">
                    .{baseDomain}
                  </span>
                </p>
                <p className="truncate text-sm text-muted-foreground">
                  {statusLabels[reservation.claim_status]}, reserved{" "}
                  {reservation.reserved_by
                    ? `by ${reservation.reserved_by}`
                    : dateFormatter.format(new Date(reservation.created_at))}
                </p>
              </div>
              {reservation.can_release && (
                <Button
                  variant="ghost"
                  className="text-muted-foreground"
                  aria-label={`Release ${reservation.subdomain}`}
                  onClick={() => onRelease(reservation)}
                >
                  <Trash2 />
                  <span className="max-sm:hidden">Release</span>
                </Button>
              )}
            </li>
          ))}
        </ul>
      )}
    </Panel>
  )
}
