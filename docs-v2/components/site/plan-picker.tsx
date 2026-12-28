"use client";

import { Check } from "lucide-react";
import { type ReactNode, useState } from "react";
import { buttonVariants } from "@/components/ui/button";
import { SIGNUP_URL } from "@/lib/hosted";
import { PLANS, type PlanId, planFeatures, rupees } from "@/lib/plans";
import { cn } from "@/lib/utils";

const periods = [
  { label: "Monthly", yearly: false },
  { label: "Yearly", yearly: true },
];
const planIds = Object.keys(PLANS) as PlanId[];

/** The page heading sits beside the period switch, so it comes in as children. */
export function PlanPicker({ children }: { children: ReactNode }) {
  const [yearly, setYearly] = useState(false);

  return (
    <>
      <div className="mb-10 flex flex-wrap items-end justify-between gap-x-10 gap-y-6">
        {children}
        <div
          role="group"
          aria-label="Billing period"
          className="inline-flex rounded-md border p-0.5"
        >
          {periods.map((period) => (
            <button
              key={period.label}
              type="button"
              aria-pressed={period.yearly === yearly}
              onClick={() => setYearly(period.yearly)}
              className={cn(
                "h-8 rounded-sm px-2.5 text-sm pointer-coarse:h-10",
                period.yearly === yearly
                  ? "bg-muted font-medium"
                  : "text-muted-foreground hover:text-foreground",
              )}
            >
              {period.label}
            </button>
          ))}
        </div>
      </div>
      <div className="grid rounded-xl border max-md:divide-y md:grid-cols-2 md:divide-x">
        {planIds.map((id) => {
          const plan = PLANS[id];
          return (
            <section
              key={id}
              aria-label={plan.name}
              className="flex flex-col p-6 sm:p-7"
            >
              <h2 className="text-lg font-semibold tracking-tight">
                {plan.name}
              </h2>
              <p className="mt-4">
                <span className="text-[52px] leading-none font-semibold tracking-[-0.03em] tabular-nums">
                  {rupees(yearly ? plan.year : plan.month)}
                </span>
                <span className="ml-2 text-muted-foreground">
                  {yearly ? "a year" : "a month"}
                </span>
              </p>
              <p className="mt-2 text-sm text-muted-foreground">
                {yearly
                  ? `Saves ${rupees(plan.month * 12 - plan.year)} a year`
                  : `Or ${rupees(plan.year)} a year`}
              </p>
              <ul className="mt-6 mb-7 space-y-2.5 text-[15px]">
                {planFeatures(id).map((feature) => (
                  <li key={feature} className="flex gap-3">
                    <Check
                      className="mt-1 size-4 shrink-0 text-(--live-ink)"
                      aria-hidden="true"
                    />
                    {feature}
                  </li>
                ))}
              </ul>
              <a
                className={cn(
                  buttonVariants({
                    size: "lg",
                    variant: id === "team" ? "default" : "outline",
                  }),
                  "mt-auto w-full",
                )}
                href={SIGNUP_URL}
              >
                Get {plan.name}
              </a>
            </section>
          );
        })}
      </div>
    </>
  );
}
