import { useState } from "react"
import { useParams } from "react-router-dom"
import { Check } from "lucide-react"
import { toast } from "sonner"
import { ReleaseReservationDialog } from "@/components/reserved-domains/ReleaseReservationDialog"
import { ReservationForm } from "@/components/reserved-domains/ReservationForm"
import { ReservationList } from "@/components/reserved-domains/ReservationList"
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
    <div className="space-y-6">
      <p className="max-w-[62ch] text-muted-foreground">
        Reserve a subdomain so your tunnel keeps the same URL every time you
        start it.
      </p>

      <ReservationForm
        baseDomain={baseDomain}
        count={reservations.length}
        limit={shared ? null : limit}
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

      <p className="flex items-start gap-2 text-sm text-muted-foreground">
        <Check className="mt-0.5 size-4 shrink-0" aria-hidden="true" />
        {shared
          ? "A reserved name is yours alone. Other teams can’t claim it."
          : "A reserved name is yours alone. Nobody else on this server can claim it, and only your own secret key can use it."}
      </p>

      <ReleaseReservationDialog
        reservation={releaseTarget}
        baseDomain={baseDomain}
        shared={shared}
        releasing={releasing}
        onClose={() => setReleaseTarget(null)}
        onRelease={releaseAndNotify}
      />
    </div>
  )
}
