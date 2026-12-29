import { useEffect, useState } from "react"
import { useParams } from "react-router-dom"
import { LoaderCircle } from "lucide-react"
import { toast } from "sonner"
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { openCheckout, type CheckoutSubscription } from "@/lib/razorpay"
import { useUserStore } from "@/lib/store"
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

// Razorpay tells the server about a payment by itself, usually in seconds.
const CONFIRM_TRIES = 15
const CONFIRM_EVERY_MS = 2000

/** A prepared payment. With starts_at the first charge is on a later day. */
interface Started extends CheckoutSubscription {
  starts_at: string | null
}

export default function Billing() {
  const { team = "" } = useParams<{ team: string }>()
  const currentUser = useUserStore((state) => state.currentUser)
  const isOwner = currentUser?.role === "owner"
  const [data, setData] = useState<BillingData | null>(null)
  const [error, setError] = useState("")
  const [busy, setBusy] = useState("")
  // A payment that starts later, which the owner has to agree to first.
  const [agree, setAgree] = useState<{ plan: Plan; started: Started } | null>(
    null,
  )
  const [cancelling, setCancelling] = useState(false)
  // A payment that Razorpay has not told the server about yet.
  const [confirming, setConfirming] = useState<{
    plan: string
    late: boolean
  } | null>(null)

  useEffect(() => {
    if (!isOwner) return
    let current = true
    loadBilling(team)
      .then((loaded) => current && setData(loaded))
      .catch((err: Error) => current && setError(err.message))
    return () => {
      current = false
    }
  }, [team, isOwner])

  useEffect(() => {
    if (!confirming || confirming.late) return
    let tries = 0
    let current = true
    const timer = setInterval(() => {
      tries += 1
      if (tries > CONFIRM_TRIES) {
        setConfirming({ ...confirming, late: true })
        return
      }
      loadBilling(team)
        .then((loaded) => {
          const { next_plan, overdue } = loaded.subscription
          if (!current || next_plan !== confirming.plan || overdue) return
          setData(loaded)
          setConfirming(null)
          toast.success("Your plan is up to date")
        })
        // The next try asks again.
        .catch(() => {})
    }, CONFIRM_EVERY_MS)
    return () => {
      current = false
      clearInterval(timer)
    }
  }, [confirming, team])

  const run = async (name: string, action: () => Promise<void>) => {
    setBusy(name)
    setError("")
    try {
      await action()
    } catch (err) {
      setError(err instanceof Error ? err.message : "The payment failed")
    } finally {
      setBusy("")
    }
  }

  const approve = async (plan: Plan, started: Started) => {
    const payment = await openCheckout(
      started,
      { description: `${plan.name} plan`, email: currentUser?.user.email },
      (message) => toast.error(message),
    )
    if (!payment) {
      toast.info("Payment cancelled")
      return
    }
    await billingRequest(team, "verify-payment", {
      razorpay_subscription_id: payment.razorpay_subscription_id,
      razorpay_payment_id: payment.razorpay_payment_id,
      razorpay_signature: payment.razorpay_signature,
    })
    setConfirming({ plan: plan.id, late: false })
  }

  const choose = (plan: Plan) =>
    run(plan.id, async () => {
      const started = await billingRequest<Started>(team, "subscribe", {
        plan: plan.id,
      })
      if (started.starts_at) setAgree({ plan, started })
      else await approve(plan, started)
    })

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

  const find = (id?: string) => data?.plans.find((plan) => plan.id === id)
  const subscription = data?.subscription
  const next = find(subscription?.next_plan)
  // Without a paid plan in force, an unpaid renewal still says which one it was.
  const plan = find(subscription?.plan) ?? next
  const given = find(data?.given_plan)
  const waiting = !!busy || !!confirming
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
      {confirming && (
        <p role="status" className="rounded-xl border p-5 font-medium">
          {confirming.late
            ? "Approved, but Razorpay has not confirmed it yet. Refresh this page in a few minutes. You don’t need to pay again."
            : "Approved. Waiting for Razorpay to confirm it."}
        </p>
      )}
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
      <Confirm
        open={!!agree}
        onClose={() => setAgree(null)}
        title={agree ? agreeTitle(agree.plan, plan) : ""}
        body={agree ? agreeBody(agree.plan, agree.started, plan) : ""}
        dismiss="Not now"
        action="Continue"
        onConfirm={() => {
          if (!agree) return
          void run(agree.plan.id, () => approve(agree.plan, agree.started))
        }}
      />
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

const agreeTitle = (chosen: Plan, current?: Plan) =>
  !current || chosen.id === current.id
    ? `Keep ${chosen.name}?`
    : `${chosen.id === "team" ? "Upgrade" : "Move"} to ${chosen.name}?`

function agreeBody(chosen: Plan, started: Started, current?: Plan) {
  const day = longDate(started.starts_at!)
  const price = rupees(chosen.amount)
  const check =
    "To check your payment method, Razorpay may take a few rupees now and give them back."
  if (current && chosen.id === "team" && current.id !== "team") {
    return `Team starts as soon as you approve it. What is left of your ${current.name} payment covers the days until ${day}. Then ${price} is charged every month. ${check}`
  }
  const change =
    current && chosen.id !== current.id
      ? `${chosen.name} starts on ${day}. Until then you keep ${current.name}.`
      : "You approve a new payment."
  return `${change} The first ${price} is charged on ${day}, and then every month. ${check}`
}

function Confirm({
  open,
  onClose,
  title,
  body,
  dismiss,
  action,
  onConfirm,
}: {
  open: boolean
  onClose: () => void
  title: string
  body: string
  dismiss: string
  action: string
  onConfirm: () => void
}) {
  return (
    <AlertDialog open={open} onOpenChange={(next) => !next && onClose()}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>{title}</AlertDialogTitle>
          <AlertDialogDescription>{body}</AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>{dismiss}</AlertDialogCancel>
          <AlertDialogAction onClick={onConfirm}>{action}</AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  )
}
