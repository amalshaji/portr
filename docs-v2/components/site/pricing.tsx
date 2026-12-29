import { Check } from "lucide-react";
import { buttonVariants } from "@/components/ui/button";
import { REPO_URL } from "@/lib/hosted";
import { MAX_RESERVED_SUBDOMAINS, PLANS } from "@/lib/plans";
import { cn } from "@/lib/utils";
import { PlanPicker } from "./plan-picker";
import { Site } from "./site";

const included = [
  "HTTPS on every address",
  "Request inspector and replay",
  "Password-protected tunnels",
  "Docker Compose support",
  "Tunnel history",
  "Sign in with GitHub or Google",
  "One custom domain",
];

const questions = [
  [
    "What’s the difference between Solo and Team?",
    "It’s the same Portr. Team lets you invite people and give them roles, share one client template, and run more at once.",
  ],
  [
    "Can I move from Solo to Team later?",
    "Yes, from Billing. Your subdomains, history and settings stay as they are.",
  ],
  [
    `What if we’re more than ${PLANS.team.people} people?`,
    `Team stops at ${PLANS.team.people} people for now. The self-hosted version has no limit.`,
  ],
  [
    "What happens at the data limit?",
    "Tunnels pause until your next month starts. We never charge extra for going over.",
  ],
  [
    "Can I get a refund?",
    "Yes. Ask within 7 days of your team’s first payment and we’ll refund all of it.",
  ],
  [
    "Can I be in more than one team?",
    "Yes. Each team has its own people, subdomains and plan, and you switch between them in the sidebar.",
  ],
  [
    "Who can read our traffic?",
    "Traffic passes through Portr’s servers to reach you, but requests are only saved on the developer’s own machine.",
  ],
];

/** Lucide's GitHub icon, which newer versions of lucide-react leave out. */
function GithubIcon() {
  return (
    <svg
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="2"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
    >
      <path d="M15 22v-4a4.8 4.8 0 0 0-1-3.5c3 0 6-2 6-5.5.08-1.25-.27-2.48-1-3.5.28-1.15.28-2.35 0-3.5 0 0-1 0-3 1.5-2.64-.5-5.36-.5-8 0C6 2 5 2 5 2c-.3 1.15-.3 2.35 0 3.5A5.403 5.403 0 0 0 4 9c0 3.5 3 5.5 6 5.5-.39.49-.68 1.05-.85 1.65-.17.6-.22 1.23-.15 1.85v4" />
      <path d="M9 18c-4.51 2-5-2-7-2" />
    </svg>
  );
}

export function Pricing() {
  return (
    <Site>
      <section className="portr-site__wrap pt-14 pb-16 sm:pt-20">
        <PlanPicker>
          <div>
            <h1 className="text-[clamp(2.6rem,6vw,4.25rem)] leading-none font-semibold tracking-[-0.03em]">
              One price for you.
              <br />
              One for your team.
            </h1>
            <p className="mt-5 max-w-[48ch] text-lg leading-snug text-muted-foreground">
              TCP tunnels come with both, and inviting a teammate doesn’t change
              the bill.
            </p>
          </div>
        </PlanPicker>
        <p className="mt-4 text-sm text-muted-foreground">
          Prices exclude GST. Cancel any time. Fair use for reserved subdomains
          is up to {MAX_RESERVED_SUBDOMAINS} per team.
        </p>
        <h2 className="mt-14 text-lg font-semibold tracking-tight">
          Both plans include
        </h2>
        <ul className="mt-5 grid gap-x-10 gap-y-3.5 sm:grid-cols-2 lg:grid-cols-3">
          {included.map((feature) => (
            <li key={feature} className="flex gap-3">
              <Check
                className="mt-1 size-4 shrink-0 text-(--live-ink)"
                aria-hidden="true"
              />
              {feature}
            </li>
          ))}
        </ul>
      </section>

      <section className="border-y bg-(--subtle)">
        <div className="portr-site__wrap flex flex-wrap items-center justify-between gap-6 py-10">
          <div>
            <h2 className="text-2xl font-semibold tracking-[-0.03em]">
              Self-hosting is free
            </h2>
            <p className="mt-1.5 text-muted-foreground">
              Run the open source server on your own domain, with no limits from
              us.
            </p>
          </div>
          <a
            className={cn(
              buttonVariants({ variant: "outline" }),
              "h-9 pointer-coarse:h-11",
            )}
            href={REPO_URL}
          >
            <GithubIcon /> View on GitHub
          </a>
        </div>
      </section>

      <section className="portr-site__wrap py-16">
        <h2 className="text-3xl font-semibold tracking-[-0.025em]">
          Questions
        </h2>
        <dl className="mt-8 grid gap-x-16 gap-y-8 md:grid-cols-2">
          {questions.map(([question, answer]) => (
            <div key={question}>
              <dt className="font-medium">{question}</dt>
              <dd className="mt-1.5 max-w-[56ch] text-muted-foreground">
                {answer}
              </dd>
            </div>
          ))}
        </dl>
      </section>
    </Site>
  );
}
