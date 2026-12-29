import { Check } from "lucide-react";
import { buttonVariants } from "@/components/ui/button";
import { SIGNUP_URL } from "@/lib/hosted";
import { PLANS, type PlanId, planFeatures, rupees } from "@/lib/plans";
import { cn } from "@/lib/utils";

const planIds = Object.keys(PLANS) as PlanId[];

export function PlanCards() {
  return (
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
                {rupees(plan.month)}
              </span>
              <span className="ml-2 text-muted-foreground">a month</span>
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
  );
}
