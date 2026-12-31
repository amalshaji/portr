import type { Metadata } from "next";
import { Pricing } from "@/components/site/pricing";
import { PLANS, rupees } from "@/lib/plans";

const title = "Pricing | Portr";
const description = `Solo is ${rupees(PLANS.solo.month)} a month. Team is ${rupees(PLANS.team.month)} a month for up to ${PLANS.team.people} people. Both include HTTP, WebSocket and TCP tunnels.`;
const url = "https://portr.dev/pricing";

export const metadata: Metadata = {
  title: { absolute: title },
  description,
  alternates: { canonical: url },
  openGraph: { title, description, url, images: "/og.png" },
  twitter: { card: "summary_large_image", title, description, images: "/og.png" },
};

export default function PricingPage() {
  return <Pricing />;
}
