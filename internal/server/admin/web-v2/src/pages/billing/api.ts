export interface Plan {
  id: string
  name: string
  features: string[]
  /** The monthly price in paise. */
  amount: number
}

export interface Plans {
  plans: Plan[]
  /** The plan the team has without paying, or empty. */
  given_plan: string
  /** No money moves in Razorpay's test mode. */
  test_mode: boolean
}

export interface Subscription {
  /** The paid plan, also in the days after a failed payment, or empty. */
  plan: string
  paid_until: string | null
  /** What the next payment is for. Empty when nothing is charged again. */
  next_plan: string
  overdue: boolean
  pauses_at: string | null
}

export interface LimitUse {
  used: number
  limit: number
}

export interface Usage {
  /** In bytes. */
  data: LimitUse
  data_resets_at: string
  http_tunnels: LimitUse
  tcp_tunnels: LimitUse
  custom_domains: LimitUse
  people: LimitUse
}

export interface Invoice {
  id: string
  plan: string
  amount: number
  method: string
  paid_at: string
  refunded_at: string | null
}

export interface BillingData extends Plans {
  subscription: Subscription
  usage: Usage | null
  invoices: Invoice[]
}

export async function loadBilling(team: string): Promise<BillingData> {
  const [plans, subscription, overview] = await Promise.all([
    billingRequest<Plans>(team, "plans"),
    billingRequest<Subscription>(team, "subscription"),
    billingRequest<Pick<BillingData, "usage" | "invoices">>(team, "overview"),
  ])
  return { ...plans, ...overview, subscription }
}

export async function billingRequest<T>(
  team: string,
  path: string,
  body?: unknown,
) {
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

export const rupees = (paise: number) =>
  new Intl.NumberFormat("en-IN", {
    style: "currency",
    currency: "INR",
    maximumFractionDigits: 0,
  }).format(paise / 100)

export const longDate = (at: string) =>
  new Intl.DateTimeFormat("en-GB", {
    day: "numeric",
    month: "long",
    year: "numeric",
  }).format(new Date(at))

export const shortDate = (at: string) =>
  new Intl.DateTimeFormat("en-GB", {
    day: "numeric",
    month: "short",
    year: "numeric",
  }).format(new Date(at))

const methods: Record<string, string> = {
  card: "Card",
  upi: "UPI AutoPay",
  emandate: "Bank mandate",
}

export const methodName = (method: string) => methods[method] ?? method
