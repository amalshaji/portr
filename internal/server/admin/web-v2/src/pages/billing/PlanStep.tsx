import { useEffect, useState } from "react"
import { LoaderCircle } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { useUserStore } from "@/lib/store"
import { AgreeDialog, Confirming, RefundNote } from "./PaymentParts"
import PlanCards from "./PlanCards"
import { loadBilling, type BillingData } from "./api"
import { usePlanPayment } from "./use-plan-payment"

/**
 * Choosing the team's first plan: right after making a team, and in place of
 * its pages until it has one.
 */
export default function PlanStep({
  team,
  onPaid,
}: {
  team: string
  onPaid: () => void
}) {
  const currentUser = useUserStore((state) => state.currentUser)
  const isOwner = currentUser?.role === "owner"
  const [data, setData] = useState<BillingData | null>(null)
  const [loadError, setLoadError] = useState("")
  const payment = usePlanPayment(team, onPaid)

  useEffect(() => {
    if (!isOwner) return
    let current = true
    loadBilling(team)
      .then((loaded) => current && setData(loaded))
      .catch((err: Error) => current && setLoadError(err.message))
    return () => {
      current = false
    }
  }, [team, isOwner])

  if (!currentUser) return <Skeleton className="h-96 w-full rounded-xl" />
  if (!isOwner) {
    return (
      <p className="rounded-xl border border-dashed px-6 py-12 text-center text-muted-foreground">
        Your team’s owner needs to choose a plan before tunnels can start.
      </p>
    )
  }

  const error = payment.error || loadError
  return (
    <div className="space-y-6">
      <p className="text-muted-foreground [overflow-wrap:anywhere]">
        {currentUser.team?.name ?? team} can open tunnels as soon as you’ve
        paid.
        {data?.test_mode && " Payments are in test mode, so no money moves."}
      </p>
      {error && (
        <p
          role="alert"
          className="rounded-xl border border-destructive p-5 font-medium"
        >
          {error}
        </p>
      )}
      {payment.confirming && <Confirming late={payment.confirming.late} />}
      {!data && !error && <Skeleton className="h-96 w-full rounded-xl" />}
      {data && (
        <>
          <PlanCards
            plans={data.plans}
            action={(plan) => (
              <Button
                size="lg"
                variant={plan.id === "team" ? "default" : "outline"}
                className="w-full"
                disabled={payment.waiting}
                onClick={() => void payment.choose(plan)}
              >
                {payment.busy === plan.id && (
                  <LoaderCircle className="animate-spin" />
                )}
                Choose {plan.name}
              </Button>
            )}
          />
          <p className="text-sm text-muted-foreground">
            {data.invoices.length === 0 && <RefundNote />}
            Plans renew every month. You can change or cancel your plan later.
          </p>
        </>
      )}
      <AgreeDialog payment={payment} />
    </div>
  )
}
