import Link from "next/link";
import type { ReactNode } from "react";
import { Callout } from "fumadocs-ui/components/callout";
import { hostedSite } from "@/lib/legal-pages";
import { MAX_RESERVED_SUBDOMAINS, PLANS, type PlanId, rupees } from "@/lib/plans";

const docs = "/docs/hosted";

/**
 * What differs on hosted Portr, for pages that are written for any server.
 * The text is here and not in the pages, because the search index holds
 * everything that is in a page, also before the hosted version is announced.
 */
const notes = {
  start: (
    <>
      You don’t have to run a server. On hosted Portr we run it for you:{" "}
      <Link href={docs}>see how to start</Link>.
    </>
  ),
  installation: (
    <>
      On hosted Portr, run <code>portr auth login</code> without{" "}
      <code>--remote</code>. The{" "}
      <Link href={`${docs}/getting-started`}>getting started guide</Link> has
      every step.
    </>
  ),
  people: (
    <>
      Adding people from the command line and passwords are only for self-hosted
      servers. On hosted Portr you{" "}
      <Link href={`${docs}/people-and-roles`}>invite people by email</Link>.
    </>
  ),
  tcp: (
    <>
      On hosted Portr the ports are open already. Your{" "}
      <Link href={`${docs}/plans-and-limits`}>plan</Link> sets how many TCP
      tunnels you can have at once.
    </>
  ),
  server: (
    <>
      This section is for people who run their own server. On hosted Portr you
      don’t need it: <Link href={docs}>see the hosted docs</Link>.
    </>
  ),
  reserved: (
    <>
      This page is about self-hosted servers. On hosted Portr a reserved name
      belongs to the whole team, and the limit is different:{" "}
      <Link href={`${docs}/addresses-and-access`}>
        see addresses and access
      </Link>
      .
    </>
  ),
  domains: (
    <>
      This page is about setting up a self-hosted server. On hosted Portr,{" "}
      <Link href={`${docs}/custom-domains`}>add your domain in the dashboard</Link>
      .
    </>
  ),
} satisfies Record<string, ReactNode>;

/** Shows nothing until the hosted site is published. */
export function HostedNote({ about }: { about: keyof typeof notes }) {
  if (!hostedSite) return null;
  return (
    <Callout type="info" title="Hosted Portr" className="portr-callout">
      {notes[about]}
    </Callout>
  );
}

export function PlanTable() {
  const { solo, team } = PLANS;
  const rows: [string, ReactNode, ReactNode][] = [
    ["Price a month", rupees(solo.month), rupees(team.month)],
    ["People", solo.people, `Up to ${team.people}`],
    ["HTTP and WebSocket tunnels at once", solo.http, team.http],
    ["TCP tunnels at once", solo.tcp, team.tcp],
    ["Data a month", `${solo.gb} GB`, `${team.gb} GB, shared`],
    ["Custom domains", 1, 1],
    ["Auto signup", "No", "Yes"],
  ];
  return (
    <table>
      <thead>
        <tr>
          <th />
          <th>{solo.name}</th>
          <th>{team.name}</th>
        </tr>
      </thead>
      <tbody>
        {rows.map(([label, ...values]) => (
          <tr key={label}>
            <td>{label}</td>
            {values.map((value, i) => (
              <td key={i}>{value}</td>
            ))}
          </tr>
        ))}
      </tbody>
    </table>
  );
}

/** Keeps numbers in the text the same as on the pricing page. */
export function PlanValue(
  props:
    | { plan: PlanId; value: "people" | "http" | "tcp" | "gb" }
    | { value: "subdomains" },
) {
  return "plan" in props
    ? PLANS[props.plan][props.value]
    : MAX_RESERVED_SUBDOMAINS;
}
