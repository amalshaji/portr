import { useEffect, useRef, useState } from "react"
import { toast } from "sonner"
import { openCheckout, type CheckoutSubscription } from "@/lib/razorpay"
import { useUserStore } from "@/lib/store"
import { billingRequest, loadBilling, type BillingData, type Plan } from "./api"

// Razorpay tells the server about a payment by itself, usually in seconds.
const CONFIRM_TRIES = 15
const CONFIRM_EVERY_MS = 2000

/** A prepared payment. With starts_at the first charge is on a later day. */
export interface Started extends CheckoutSubscription {
  starts_at: string | null
}

export type PlanPayment = ReturnType<typeof usePlanPayment>

/** Paying for a plan, up to where the server says that the team has it. */
export function usePlanPayment(
  team: string,
  onPaid: (data: BillingData) => void,
) {
  const email = useUserStore((state) => state.currentUser?.user.email)
  /** The plan being paid for, or the name of what runs. */
  const [busy, setBusy] = useState("")
  const [error, setError] = useState("")
  // A payment that starts later, which the owner has to agree to first.
  const [agree, setAgree] = useState<{ plan: Plan; started: Started } | null>(
    null,
  )
  // A payment that Razorpay has not told the server about yet.
  const [confirming, setConfirming] = useState<{
    plan: string
    late: boolean
  } | null>(null)
  const paid = useRef(onPaid)
  useEffect(() => {
    paid.current = onPaid
  })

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
          setConfirming(null)
          paid.current(loaded)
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
      { description: `${plan.name} plan`, email },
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

  return {
    busy,
    error,
    confirming,
    waiting: !!busy || !!confirming,
    agree,
    run,
    choose,
    /** The owner said yes to a payment that starts later. */
    confirmAgreed: () => {
      if (agree) {
        void run(agree.plan.id, () => approve(agree.plan, agree.started))
      }
    },
    dismissAgreed: () => setAgree(null),
  }
}
