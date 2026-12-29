import { useEffect, useState } from "react"
import { useParams } from "react-router-dom"
import { LoaderCircle } from "lucide-react"
import { toast } from "sonner"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { refreshTeamPlan } from "@/hooks/use-team-plan"
import { useUserStore } from "@/lib/store"
import { AgreeDialog, Confirm, Confirming, RefundNote } from "./PaymentParts"
import PlanCards from "./PlanCards"
import { CurrentPlan, Invoices, UsagePanel } from "./PlanDetails"
import {
  billingRequest,
  loadBilling,
  longDate,
  methodName,
  rupees,
  type BillingData,
  type Plan,
  type Subscription,
} from "./api"
import { usePlanPayment } from "./use-plan-payment"

export default function Billing() {
  const { team = "" } = useParams<{ team: string }>()
  const currentUser = useUserStore((state) => state.currentUser)
  const isOwner = currentUser?.role === "owner"
  const [data, setData] = useState<BillingData | null>(null)
  const [loadError, setLoadError] = useState("")
  const [cancelling, setCancelling] = useState(false)
  const payment = usePlanPayment(team, (loaded) => {
    setData(loaded)
    // Other pages stop saying that tunnels are paused.
    void refreshTeamPlan(team)
    toast.success("Your plan is up to date")
  })
  const { run, choose, busy, confirming } = payment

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

  const cancel = () =>
    run("cancel", async () => {
      const subscription = await billingRequest<Subscription>(
        team,
        "cancel",
        {},
      )
      setData((loaded) => loaded && { ...loaded, subscription })
      toast.success("You won’t be charged again")
    })

  if (currentUser && !isOwner) {
    return (
      <p className="rounded-xl border border-dashed px-6 py-12 text-center text-muted-foreground">
        Only the team’s owner can see billing.
      </p>
    )
  }

  const error = payment.error || loadError
  const find = (id?: string) => data?.plans.find((plan) => plan.id === id)
  const subscription = data?.subscription
  const next = find(subscription?.next_plan)
  // Without a paid plan in force, an unpaid renewal still says which one it was.
  const plan = find(subscription?.plan) ?? next
  const given = find(data?.given_plan)
  const waiting = payment.waiting
  const paused =
    !!subscription?.pauses_at && new Date(subscription.pauses_at) <= new Date()

  const action = (card: Plan) => {
    const isCurrent = card.id === plan?.id
    const settled = isCurrent && next?.id === card.id && !subscription?.overdue
    if (settled || (plan && next?.id === card.id && !isCurrent)) {
      return (
        <Button size="lg" variant="outline" className="w-full" disabled>
          {settled
            ? "Your plan"
            : `Starts ${longDate(subscription!.paid_until!)}`}
        </Button>
      )
    }
    // The server refuses Solo while the team has more than one person.
    const extra = (data?.usage?.people.used ?? 0) - 1
    if (card.id === "solo" && plan?.id === "team" && extra > 0) {
      return (
        <p className="text-sm text-muted-foreground">
          To move to Solo, first remove {extra}{" "}
          {extra === 1 ? "person or invite" : "people and invites"}.
        </p>
      )
    }
    const label = !plan
      ? `Choose ${card.name}`
      : isCurrent
        ? subscription?.overdue
          ? `Pay for ${card.name}`
          : `Keep ${card.name}`
        : `${card.id === "team" ? "Upgrade" : "Move"} to ${card.name}`
    return (
      <Button
        size="lg"
        variant={card.id === "team" ? "default" : "outline"}
        className="w-full"
        disabled={waiting}
        onClick={() => void choose(card)}
      >
        {busy === card.id && <LoaderCircle className="animate-spin" />}
        {label}
      </Button>
    )
  }

  return (
    <>
      {data?.test_mode && (
        <p className="text-muted-foreground">
          Payments are in test mode, so no money moves.
        </p>
      )}
      {error && (
        <p
          role="alert"
          className="rounded-xl border border-destructive p-5 font-medium"
        >
          {error}
        </p>
      )}
      {confirming && <Confirming late={confirming.late} />}
      {!data && !error && <Skeleton className="h-96 w-full rounded-xl" />}
      {data && subscription && (
        <>
          {subscription.overdue && next && !confirming && (
            <div
              role="alert"
              className="flex flex-wrap items-center justify-between gap-4 rounded-xl border border-destructive p-5"
            >
              <div>
                <p className="font-medium">
                  {rupees(next.amount)} is overdue
                </p>
                <p className="mt-0.5 text-sm text-muted-foreground">
                  {paused
                    ? "The payment failed. Tunnels start again as soon as you pay."
                    : `The payment failed. Tunnels pause on ${longDate(subscription.pauses_at!)} unless you pay.`}
                </p>
              </div>
              <Button disabled={waiting} onClick={() => void choose(next)}>
                {busy === next.id && <LoaderCircle className="animate-spin" />}
                Pay {rupees(next.amount)}
              </Button>
            </div>
          )}
          {given && (
            <p className="rounded-xl border p-5 font-medium">
              Your team has the {given.name} plan for free.
            </p>
          )}
          {(plan || data.usage) && (
            <div className="grid gap-6 lg:grid-cols-[minmax(0,1fr)_minmax(0,1.2fr)]">
              {plan && (
                <CurrentPlan
                  plan={plan}
                  next={next}
                  subscription={subscription}
                />
              )}
              {data.usage && <UsagePanel usage={data.usage} />}
            </div>
          )}
          <section className={plan ? "pt-6" : undefined}>
            {plan && (
              <h2 className="mb-3 text-lg font-semibold tracking-tight">
                Change plan
              </h2>
            )}
            <PlanCards plans={data.plans} action={action} />
            {!plan && (
              <p className="mt-6 text-sm text-muted-foreground">
                {data.invoices.length === 0 && <RefundNote />}
                Plans renew every month. You can change or cancel your plan
                later.
              </p>
            )}
          </section>
          {next && (
            <section className="mt-6 overflow-hidden rounded-xl border">
              <div className="p-5 sm:p-6">
                <h2 className="text-lg font-semibold tracking-tight">
                  Payment method
                </h2>
                <p className="mt-1 text-sm text-muted-foreground">
                  {data.invoices[0]?.method
                    ? methodName(data.invoices[0].method)
                    : "Shown after the first payment"}
                </p>
              </div>
              <div className="flex flex-wrap items-center justify-between gap-3 border-t bg-subtle px-5 py-3 text-sm text-muted-foreground sm:px-6">
                <span>{rupees(next.amount)} is charged every month</span>
                <Button
                  variant="outline"
                  disabled={waiting}
                  onClick={() => setCancelling(true)}
                >
                  {busy === "cancel" && (
                    <LoaderCircle className="animate-spin" />
                  )}
                  Cancel plan
                </Button>
              </div>
            </section>
          )}
          {data.invoices.length > 0 && (
            <Invoices invoices={data.invoices} plans={data.plans} />
          )}
        </>
      )}
      <AgreeDialog payment={payment} current={plan} />
      <Confirm
        open={cancelling}
        onClose={() => setCancelling(false)}
        title={`Cancel the ${plan?.name} plan?`}
        body={
          subscription?.overdue || !subscription?.paid_until
            ? "You won’t be charged again, and your tunnels stop. Nothing is deleted."
            : `You keep it until ${longDate(subscription.paid_until)} and won’t be charged again. After that your tunnels stop. Nothing is deleted.`
        }
        dismiss="Keep plan"
        action="Cancel plan"
        onConfirm={() => void cancel()}
      />
    </>
  )
}
