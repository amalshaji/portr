import {
  LegalPage,
  legalMetadata,
  SupportEmail,
} from "@/components/site/legal/legal-page";

export const metadata = legalMetadata(
  "Refunds and cancellation",
  "/refunds",
  "Get a full refund within 7 days of your first payment, and cancel at any time.",
);

export default function RefundsPage() {
  return (
    <LegalPage
      title="Refunds and cancellation"
      updated="28 December 2026"
      intro="If Portr isn’t right for you, ask within 7 days of your team’s first payment and we will refund all of it. You can cancel at any time."
    >
      <h2>The 7-day refund</h2>
      <p>
        This covers a team’s first payment, on Solo or Team, monthly or yearly.
        You don’t need to give a reason. The plan ends when we refund it. We may
        refuse a refund if the team broke the acceptable use policy or if someone
        is claiming it again and again.
      </p>

      <h2>Later payments</h2>
      <p>
        We do not usually refund renewals or part of a period. Cancel before the
        renewal date to avoid the next charge. We will refund you if:
      </p>
      <ul>
        <li>we charged you twice or charged the wrong amount</li>
        <li>we charged you after you cancelled</li>
        <li>we close the service before your paid period ends</li>
      </ul>

      <h2>How to ask</h2>
      <p>
        Write to <SupportEmail /> from the team owner’s email address, with the
        team’s name. We answer within 2 working days. Once we approve a refund,
        the money goes back to the card, bank account or UPI ID you paid with,
        usually within 5 to 7 working days.
      </p>

      <h2>Cancelling</h2>
      <p>
        The team owner can cancel from Billing in the dashboard. Tunnels keep
        working until the end of the period you have paid for, and we do not
        charge you again.
      </p>
    </LegalPage>
  );
}
