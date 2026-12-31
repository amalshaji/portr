import { Progress } from "@/components/ui/progress"
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table"
import {
  longDate,
  rupees,
  shortDate,
  type Invoice,
  type LimitUse,
  type Plan,
  type Subscription,
  type Usage,
} from "./api"

const heading = "text-lg font-semibold tracking-tight"

/** What the team pays, and what happens at the end of the paid time. */
export function CurrentPlan({
  plan,
  next,
  subscription,
}: {
  plan: Plan
  next?: Plan
  subscription: Subscription
}) {
  const until = subscription.paid_until && longDate(subscription.paid_until)
  return (
    <section className="flex flex-col rounded-xl border p-5 sm:p-6">
      <h2 className={heading}>{plan.name} plan</h2>
      <p className="mt-6 text-[56px] leading-none font-semibold tracking-[-0.03em] tabular-nums">
        {rupees(plan.amount)}
      </p>
      {!subscription.overdue && until && (
        <p className="mt-3 text-muted-foreground">
          {next ? `Next bill on ${until}` : `Ends on ${until}`}
        </p>
      )}
      {next && next.id !== plan.id && (
        <p className="mt-3">You move to {next.name} on that day.</p>
      )}
      {!next && <p className="mt-3">You won’t be charged again.</p>}
      <p className="mt-auto pt-8 text-sm text-muted-foreground">
        {plan.id === "team"
          ? "One flat price for the whole team."
          : "For one person. Move to Team when you want to invite others."}
      </p>
    </section>
  )
}

const gigabytes = (bytes: number) => {
  const amount = bytes / 1e9
  return amount > 0 && amount < 0.1
    ? "Under 0.1"
    : amount.toLocaleString("en-IN", { maximumFractionDigits: 1 })
}

export function UsagePanel({ usage }: { usage: Usage }) {
  const rows: [string, LimitUse, string?][] = [
    [
      "Data this month",
      usage.data,
      `${gigabytes(usage.data.used)} of ${gigabytes(usage.data.limit)} GB`,
    ],
    ["HTTP and WebSocket tunnels", usage.http_tunnels],
    ["TCP tunnels", usage.tcp_tunnels],
    ["Custom domains", usage.custom_domains],
    ["People and invites", usage.people],
  ]
  return (
    <section className="rounded-xl border p-5 sm:p-6">
      <h2 className={heading}>Usage</h2>
      <div className="mt-5 space-y-5">
        {rows.map(([label, use, custom]) => {
          const text = custom ?? `${use.used} of ${use.limit}`
          return (
            <div key={label}>
              <div className="mb-2 flex justify-between gap-4 text-sm">
                <span>{label}</span>
                <span className="text-muted-foreground tabular-nums">
                  {text}
                </span>
              </div>
              <Progress
                value={
                  use.limit ? Math.min(100, (use.used / use.limit) * 100) : 0
                }
                aria-label={`${label}: ${text}`}
                className="h-1.5 bg-muted"
              />
            </div>
          )
        })}
      </div>
      <p className="mt-6 text-sm text-muted-foreground">
        At the data limit, tunnels pause until {longDate(usage.data_resets_at)}.
        You’re never charged extra for data.
      </p>
    </section>
  )
}

export function Invoices({
  invoices,
  plans,
}: {
  invoices: Invoice[]
  plans: Plan[]
}) {
  return (
    <section className="pt-6">
      <h2 className={`mb-3 ${heading}`}>Invoices</h2>
      <div className="rounded-xl border">
        <Table>
          <TableHeader>
            <TableRow className="hover:bg-transparent">
              <TableHead className="pl-5">Date</TableHead>
              <TableHead>For</TableHead>
              <TableHead className="pr-5 text-right">Paid</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {invoices.map((invoice) => (
              <TableRow key={invoice.id}>
                <TableCell className="h-12 pl-5">
                  {shortDate(invoice.paid_at)}
                </TableCell>
                <TableCell className="text-muted-foreground">
                  {plans.find((plan) => plan.id === invoice.plan)?.name ??
                    invoice.plan}
                  {invoice.refunded_at && ", refunded"}
                </TableCell>
                <TableCell className="pr-5 text-right tabular-nums">
                  {rupees(invoice.amount)}
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
    </section>
  )
}
