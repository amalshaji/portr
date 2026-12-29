import type { ReactNode } from "react"
import { Check } from "lucide-react"
import { rupees, type Plan } from "./api"

/** Solo and Team side by side. The caller supplies each plan's button. */
export default function PlanCards({
  plans,
  action,
}: {
  plans: Plan[]
  action: (plan: Plan) => ReactNode
}) {
  return (
    <div className="grid rounded-xl border max-md:divide-y md:grid-cols-2 md:divide-x">
      {plans.map((plan) => (
        <section
          key={plan.id}
          aria-label={plan.name}
          className="flex flex-col p-6 sm:p-7"
        >
          <h2 className="text-lg font-semibold tracking-tight">{plan.name}</h2>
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
          <div className="mt-auto">{action(plan)}</div>
        </section>
      ))}
    </div>
  )
}
