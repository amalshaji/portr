import { useState } from "react"
import { useParams } from "react-router-dom"
import { Check, Globe } from "lucide-react"
import { toast } from "sonner"
import { ReleaseReservationDialog } from "@/components/reserved-domains/ReleaseReservationDialog"
import { ReservationForm } from "@/components/reserved-domains/ReservationForm"
import { ReservationList } from "@/components/reserved-domains/ReservationList"
import Panel from "@/components/Panel"
import { useReservedDomains } from "@/hooks/use-reserved-domains"
import type { ReservedSubdomain } from "@/types"

export default function ReservedDomains() {
  const { team } = useParams<{ team: string }>()
  const {
    reservations,
    limit,
    shared,
    baseDomain,
    loading,
    loadError,
    submitting,
    releasing,
    loadReservations,
    reserve,
    release,
  } = useReservedDomains(team)
  const [releaseTarget, setReleaseTarget] =
    useState<ReservedSubdomain | null>(null)

  const reserveAndNotify = async (subdomain: string) => {
    const created = await reserve(subdomain)
    toast.success(`${created.subdomain}.${baseDomain} reserved`)
  }

  const releaseAndNotify = async () => {
    if (!releaseTarget) return
    try {
      await release(releaseTarget)
      toast.success(
        releaseTarget.claim_status === "idle"
          ? "Reservation released"
          : "Reservation released. The tunnel keeps this name until it stops.",
      )
      setReleaseTarget(null)
    } catch (error) {
      toast.error(
        error instanceof Error ? error.message : "Reservation could not be released",
      )
    }
  }

  return (
    <div className="mx-auto w-full max-w-5xl space-y-7">
      <header className="flex items-start gap-3">
        <div className="mt-0.5 flex size-9 shrink-0 items-center justify-center rounded-md border border-border bg-muted/50">
          <Globe className="size-4" aria-hidden="true" />
        </div>
        <div>
          <h2 className="text-xl font-semibold">Reserved domains</h2>
          <p className="mt-1 text-sm text-muted-foreground">
            Reserve a subdomain so your tunnel keeps the same URL every time you
            start it.
          </p>
        </div>
      </header>

      <Panel flush>
        <ReservationForm
          baseDomain={baseDomain}
          count={reservations.length}
          limit={limit}
          loading={loading}
          submitting={submitting}
          onReserve={reserveAndNotify}
        />
        <ReservationList
          reservations={reservations}
          baseDomain={baseDomain}
          shared={shared}
          loading={loading}
          loadError={loadError}
          onRetry={() => void loadReservations()}
          onRelease={setReleaseTarget}
        />
      </Panel>

      <div className="flex items-start gap-2 text-xs text-muted-foreground">
        <Check className="mt-0.5 size-3.5 shrink-0" aria-hidden="true" />
        <p>
          {shared
            ? "Anyone in your team can use these names. No other team can claim them."
            : "Reservations are unique across this Portr deployment. Other credentials cannot claim them."}
        </p>
      </div>

      <ReleaseReservationDialog
        reservation={releaseTarget}
        baseDomain={baseDomain}
        releasing={releasing}
        onClose={() => setReleaseTarget(null)}
        onRelease={releaseAndNotify}
      />
    </div>
  )
}
