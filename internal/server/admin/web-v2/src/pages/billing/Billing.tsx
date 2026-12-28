import { useEffect, useState } from "react"
import { useParams } from "react-router-dom"
import { LoaderCircle } from "lucide-react"
import { toast } from "sonner"
import Panel from "@/components/Panel"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { openCheckout, type CheckoutOrder } from "@/lib/razorpay"
import { useUserStore } from "@/lib/store"

interface Plan {
  id: string
  name: string
  people: string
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
      <p className="text-muted-foreground">
        Only the team owner can see billing.
      </p>
    )
  }

  return (
    <Panel
      title="Plans"
      description="Payments are in test mode. No money moves, and paying does not turn a plan on yet."
      flush
    >
      {error && (
        <p role="alert" className="border-b px-5 py-3 text-sm text-destructive">
          {error}
        </p>
      )}
      {!plans && !error && (
        <div className="p-5">
          <Skeleton className="h-4 w-full max-w-60" />
        </div>
      )}
      <ul className="divide-y">
        {plans?.map((plan) => (
          <li
            key={plan.id}
            className="flex items-center justify-between gap-4 px-5 py-4"
          >
            <div>
              <p className="font-medium">{plan.name}</p>
              <p className="text-sm text-muted-foreground">
                {rupees(plan.amount)} a month · {plan.people}
              </p>
            </div>
            <Button
              variant="outline"
              disabled={paying !== null}
              aria-label={`Pay ${rupees(plan.amount)} for ${plan.name}`}
              onClick={() => void pay(plan)}
            >
              {paying === plan.id && <LoaderCircle className="animate-spin" />}
              Pay {rupees(plan.amount)}
            </Button>
          </li>
        ))}
      </ul>
    </Panel>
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
