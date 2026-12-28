import Link from "next/link";
import { buttonVariants } from "@/components/ui/button";
import { SIGNUP_URL, TUNNEL_DOMAIN } from "@/lib/hosted";
import { PLANS, rupees } from "@/lib/plans";
import { Site } from "./site";
import { TunnelDemo } from "./tunnel-demo";

const payload = `{
  "event": "payment.captured",
  "amount": 49900,
  "currency": "INR"
}`;

const reserved = [
  { name: "checkout-api", person: "Asha", live: true },
  { name: "storefront", person: "Meera", live: true },
  { name: "razorpay-hooks", person: "Dev", live: false },
  { name: "admin-preview", person: "Farah", live: false },
];

function CreateTeam() {
  return (
    <a className={buttonVariants({ size: "lg" })} href={SIGNUP_URL}>
      Create a team
    </a>
  );
}

export function Home() {
  return (
    <Site>
      <section className="portr-site__wrap pt-14 pb-16 sm:pt-20 sm:pb-24">
        <div className="mb-12 grid items-end gap-6 md:grid-cols-[minmax(0,1.5fr)_minmax(0,1fr)] md:gap-12">
          <h1 className="text-[clamp(2.6rem,7vw,5rem)] leading-[0.98] font-semibold tracking-[-0.03em]">
            Give localhost a public URL
          </h1>
          <div>
            <p className="text-lg leading-snug text-muted-foreground">
              Run one command and share what you’re building with your team, a
              client or a webhook.
            </p>
            <div className="mt-6 flex flex-wrap gap-3">
              <CreateTeam />
              <Link
                className={buttonVariants({ size: "lg", variant: "outline" })}
                href="/pricing"
              >
                See pricing
              </Link>
            </div>
          </div>
        </div>
        <TunnelDemo />
      </section>

      <section className="border-y">
        <div className="portr-site__wrap grid md:grid-cols-2 md:divide-x">
          <div className="py-12 md:py-16 md:pr-12">
            <h2 className="text-3xl leading-tight font-semibold tracking-[-0.025em]">
              See the exact request, then run it again
            </h2>
            <p className="mt-3 max-w-[48ch] text-muted-foreground">
              Every request is kept on your machine with its headers and body.
              Fix the handler and replay it, edited if you like, without waiting
              for the sender.
            </p>
            <div className="mt-8 overflow-hidden rounded-xl border">
              <div className="flex flex-wrap items-center justify-between gap-2 border-b px-4 py-2.5">
                <p className="font-mono text-[13px]">
                  <span className="text-muted-foreground">POST</span>{" "}
                  /webhooks/razorpay
                </p>
                <span
                  className="rounded-md border px-3 py-1.5 text-sm font-medium"
                  aria-hidden="true"
                >
                  Replay
                </span>
              </div>
              <pre className="overflow-x-auto bg-(--subtle) p-4 font-mono text-[13px] leading-6">
                {payload}
              </pre>
            </div>
          </div>
          <div className="border-t py-12 md:border-t-0 md:py-16 md:pl-12">
            <h2 className="text-3xl leading-tight font-semibold tracking-[-0.025em]">
              Names your team can rely on
            </h2>
            <p className="mt-3 max-w-[48ch] text-muted-foreground">
              Reserve a subdomain and it stays yours between sessions, so
              webhook settings and shared links keep working.
            </p>
            <ul className="mt-8 divide-y rounded-xl border">
              {reserved.map(({ name, person, live }) => (
                <li
                  key={name}
                  className="flex items-center gap-3 px-4 py-3 text-sm"
                >
                  <span
                    aria-hidden="true"
                    className={
                      live
                        ? "size-2 rounded-full bg-(--live)"
                        : "size-2 rounded-full border border-muted-foreground/60"
                    }
                  />
                  <span className="flex-1 truncate">
                    <b className="font-medium">{name}</b>
                    <span className="text-muted-foreground">
                      .{TUNNEL_DOMAIN}
                    </span>
                  </span>
                  <span className="text-muted-foreground">
                    {live ? `${person}, live` : person}
                  </span>
                </li>
              ))}
            </ul>
          </div>
        </div>
      </section>

      <section className="portr-site__wrap flex flex-wrap items-end justify-between gap-8 py-16 sm:py-24">
        <div>
          <h2 className="text-[clamp(2rem,5vw,3.25rem)] leading-none font-semibold tracking-[-0.03em]">
            {rupees(PLANS.solo.month)} for you,
            <br />
            {rupees(PLANS.team.month)} for the whole team
          </h2>
          <p className="mt-4 max-w-[52ch] text-lg text-muted-foreground">
            Per month, with TCP in both. A team is up to {PLANS.team.people}{" "}
            people for one flat price. Portr is open source too, so you can
            always run your own server for free.
          </p>
        </div>
        <CreateTeam />
      </section>
    </Site>
  );
}
