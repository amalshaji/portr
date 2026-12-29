import { useEffect, useState } from "react"
import { useParams } from "react-router-dom"
import { Check, LoaderCircle } from "lucide-react"
import { toast } from "sonner"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { openCheckout, type CheckoutSubscription } from "@/lib/razorpay"
import { useUserStore } from "@/lib/store"

interface Plan {
  id: string
  name: string
  features: string[]
  amount: number
}

interface Plans {
  plans: Plan[]
  /** The plan the team pays for, or empty. */
  current_plan: string
  /** The plan the team has without paying, or empty. */
  given_plan: string
}

// Razorpay tells the server about a payment by itself, usually in seconds.
const CONFIRM_TRIES = 15
const CONFIRM_EVERY_MS = 2000

const rupees = (paise: number) =>
  new Intl.NumberFormat("en-IN", {
    style: "currency",
    currency: "INR",
    maximumFractionDigits: 0,
  }).format(paise / 100)

export default function Billing() {
  const { team = "" } = useParams<{ team: string }>()
  const currentUser = useUserStore((state) => state.currentUser)
  const isOwner = currentUser?.role === "owner"
  const [data, setData] = useState<Plans | null>(null)
  // A payment that Razorpay has not told the server about yet.
  const [confirming, setConfirming] = useState<"" | "waiting" | "late">("")
  const [error, setError] = useState("")
  const [paying, setPaying] = useState<string | null>(null)

  useEffect(() => {
    if (!isOwner) return
    let current = true
    request<Plans>(team, "plans")
      .then((loaded) => current && setData(loaded))
      .catch((err: Error) => current && setError(err.message))
    return () => {
      current = false
    }
  }, [team, isOwner])

  useEffect(() => {
    if (confirming !== "waiting") return
    let tries = 0
    let current = true
    const timer = setInterval(() => {
      tries += 1
      if (tries > CONFIRM_TRIES) {
        setConfirming("late")
        return
      }
      request<Plans>(team, "plans")
        .then((loaded) => {
          if (!current || !loaded.current_plan) return
          setData(loaded)
          setConfirming("")
          toast.success("Your plan is on")
        })
        // The next try asks again.
        .catch(() => {})
    }, CONFIRM_EVERY_MS)
    return () => {
      current = false
      clearInterval(timer)
    }
  }, [confirming, team])

  const pay = async (plan: Plan) => {
    setPaying(plan.id)
    setError("")
    try {
      const subscription = await request<CheckoutSubscription>(team, "subscribe", {
        plan: plan.id,
      })
      const payment = await openCheckout(
        subscription,
        { description: `${plan.name} plan`, email: currentUser?.user.email },
        (message) => toast.error(message),
      )
      if (!payment) {
        toast.info("Payment cancelled")
        return
      }
      await request(team, "verify-payment", {
        razorpay_subscription_id: payment.razorpay_subscription_id,
        razorpay_payment_id: payment.razorpay_payment_id,
        razorpay_signature: payment.razorpay_signature,
      })
      setConfirming("waiting")
    } catch (err) {
      setError(err instanceof Error ? err.message : "The payment failed")
    } finally {
      setPaying(null)
    }
  }

  const given = data?.plans.find((plan) => plan.id === data.given_plan)

  if (currentUser && !isOwner) {
    return (
      <p className="rounded-xl border border-dashed px-6 py-12 text-center text-muted-foreground">
        Only the team’s owner can see billing.
      </p>
    )
  }

  return (
    <>
      <p className="text-muted-foreground">
        Payments are in test mode, so no money moves.
      </p>
      {given && (
        <p className="rounded-xl border p-5 font-medium">
          Your team has the {given.name} plan for free.
        </p>
      )}
      {confirming && (
        <p role="status" className="rounded-xl border p-5 font-medium">
          {confirming === "waiting"
            ? "Payment received. Waiting for Razorpay to confirm it."
            : "Payment received, but Razorpay has not confirmed it yet. Refresh this page in a few minutes. You don’t need to pay again."}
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
      {!data && !error && <Skeleton className="h-96 w-full rounded-xl" />}
      {data && (
        <div className="grid rounded-xl border max-md:divide-y md:grid-cols-2 md:divide-x">
          {data.plans.map((plan) => (
            <section
              key={plan.id}
              aria-label={plan.name}
              className="flex flex-col p-6 sm:p-7"
            >
              <h2 className="text-lg font-semibold tracking-tight">
                {plan.name}
              </h2>
              <p className="mt-4">
                <span className="text-[52px] leading-none font-semibold tracking-[-0.03em] tabular-nums">
                  {rupees(plan.amount)}
                </span>
                <span className="ml-2 text-muted-foreground">a month</span>
              </p>
              <ul className="mt-6 mb-7 space-y-2.5 text-[15px]">
                {plan.features.map((feature) => (
                  <li key={feature} className="flex gap-3">
                    <Check
                      className="mt-1 size-4 shrink-0 text-live-ink"
                      aria-hidden="true"
                    />
                    {feature}
                  </li>
                ))}
              </ul>
              <div className="mt-auto">
                {data.current_plan && data.current_plan !== plan.id ? (
                  <p className="text-sm text-muted-foreground">
                    You can’t change plans here yet.
                  </p>
                ) : (
                  <Button
                    size="lg"
                    variant={
                      plan.id === "team" && !data.current_plan
                        ? "default"
                        : "outline"
                    }
                    className="w-full"
                    disabled={
                      paying !== null || !!confirming || !!data.current_plan
                    }
                    onClick={() => void pay(plan)}
                  >
                    {paying === plan.id && (
                      <LoaderCircle className="animate-spin" />
                    )}
                    {data.current_plan ? "Your plan" : `Choose ${plan.name}`}
                  </Button>
                )}
              </div>
            </section>
          ))}
        </div>
      )}
      {data && !data.current_plan && (
        <p className="text-sm text-muted-foreground">
          Plans renew every month.
        </p>
      )}
    </>
  )
}

async function request<T>(team: string, path: string, body?: unknown) {
  const response = await fetch(`/api/v1/billing/${path}`, {
    method: body ? "POST" : "GET",
    headers: { "Content-Type": "application/json", "x-team-slug": team },
    body: body ? JSON.stringify(body) : undefined,
  })
  const data = await response.json().catch(() => ({}))
  if (!response.ok) {
    throw new Error(data.error || "Something went wrong. Try again.")
  }
  return data as T
}
