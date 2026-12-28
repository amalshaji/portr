import { useEffect, useState } from "react"
import { useParams } from "react-router-dom"
import { Check, LoaderCircle } from "lucide-react"
import { toast } from "sonner"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { openCheckout, type CheckoutOrder } from "@/lib/razorpay"
import { useUserStore } from "@/lib/store"

interface Plan {
  id: string
  name: string
  features: string[]
  amount: number
}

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
  const [plans, setPlans] = useState<Plan[] | null>(null)
  const [error, setError] = useState("")
  const [paying, setPaying] = useState<string | null>(null)

  useEffect(() => {
    if (!isOwner) return
    let current = true
    request<{ plans: Plan[] }>(team, "plans")
      .then((data) => current && setPlans(data.plans))
      .catch((err: Error) => current && setError(err.message))
    return () => {
      current = false
    }
  }, [team, isOwner])

  const pay = async (plan: Plan) => {
    setPaying(plan.id)
    setError("")
    try {
      const order = await request<CheckoutOrder>(team, "create-order", {
        plan: plan.id,
      })
      const payment = await openCheckout(
        order,
        { description: `${plan.name} plan`, email: currentUser?.user.email },
        (message) => toast.error(message),
      )
      if (!payment) {
        toast.info("Payment cancelled")
        return
      }
      await request(team, "verify-payment", {
        razorpay_order_id: payment.razorpay_order_id,
        razorpay_payment_id: payment.razorpay_payment_id,
        razorpay_signature: payment.razorpay_signature,
      })
      toast.success("Test payment verified")
    } catch (err) {
      setError(err instanceof Error ? err.message : "The payment failed")
    } finally {
      setPaying(null)
    }
  }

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
        Payments are in test mode. No money moves, and paying does not turn a
        plan on yet.
      </p>
      {error && (
        <p
          role="alert"
          className="rounded-xl border border-destructive p-5 font-medium"
        >
          {error}
        </p>
      )}
      {!plans && !error && <Skeleton className="h-96 w-full rounded-xl" />}
      {plans && (
        <div className="grid rounded-xl border max-md:divide-y md:grid-cols-2 md:divide-x">
          {plans.map((plan) => (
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
              <Button
                size="lg"
                variant={plan.id === "team" ? "default" : "outline"}
                className="mt-auto w-full"
                disabled={paying !== null}
                onClick={() => void pay(plan)}
              >
                {paying === plan.id && <LoaderCircle className="animate-spin" />}
                Choose {plan.name}
              </Button>
            </section>
          ))}
        </div>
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
