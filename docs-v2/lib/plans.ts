/** Prices are in rupees, before GST. Keep in step with the plans the server enforces. */
export const PLANS = {
  solo: {
    name: "Solo",
    month: 99,
    year: 999,
    people: 1,
    http: 3,
    tcp: 1,
    subdomains: 3,
    customDomains: 1,
    gb: 10,
  },
  team: {
    name: "Team",
    month: 499,
    year: 4999,
    people: 10,
    http: 20,
    tcp: 5,
    subdomains: 20,
    customDomains: 5,
    gb: 50,
  },
} as const;

export type PlanId = keyof typeof PLANS;

export const rupees = (amount: number) => `₹${amount.toLocaleString("en-IN")}`;

const count = (n: number, noun: string) => `${n} ${noun}${n === 1 ? "" : "s"}`;

export function planFeatures(id: PlanId) {
  const plan = PLANS[id];
  const isTeam = id === "team";
  return [
    isTeam ? `Up to ${plan.people} people, one flat price` : "One person",
    `${count(plan.http, "HTTP or WebSocket tunnel")} at once`,
    `${count(plan.tcp, "TCP tunnel")} at once`,
    count(plan.subdomains, "reserved subdomain"),
    count(plan.customDomains, "custom domain"),
    `${plan.gb} GB of data a month${isTeam ? ", shared" : ""}`,
    ...(isTeam ? ["Roles, invites and a shared client template"] : []),
  ];
}
