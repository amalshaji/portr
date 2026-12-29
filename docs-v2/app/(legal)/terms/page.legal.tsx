import Link from "next/link";
import {
  LegalPage,
  legalMetadata,
  SupportEmail,
} from "@/components/site/legal/legal-page";
import { companyFact } from "@/lib/company";
import { REPO_URL } from "@/lib/hosted";
import { hostedSite } from "@/lib/legal-pages";
import { PLANS } from "@/lib/plans";

export const metadata = legalMetadata(
  "Terms of service",
  "/terms",
  "The agreement between you and Portr when you use the hosted service.",
);

export default function TermsPage() {
  return (
    <LegalPage
      title="Terms of service"
      updated="28 December 2026"
      intro={`These terms are an agreement between you and ${companyFact("legalName")} (“Portr”, “we”) for the hosted Portr service at app.portr.dev and portr.space. By creating an account, you accept them.`}
    >
      <h2>What these terms cover</h2>
      <p>
        They cover the hosted service only. The open source software has its own
        license, which is in the <a href={REPO_URL}>Portr repository</a>. If you
        run your own server, these terms do not apply to it.
      </p>

      <h2>Your account and team</h2>
      <ul>
        <li>
          You must be at least 18. If you use Portr for a business, you confirm
          that you may accept these terms for it.
        </li>
        <li>
          Keep your sign-in methods and access keys private. You are responsible
          for what happens through them. Tell us quickly if one is exposed.
        </li>
        <li>
          Each team has one owner, who controls its billing and can delete it.
          Owners and admins control who is in the team and what they can do.
        </li>
      </ul>

      <h2>Your content</h2>
      <p>
        What you send through your tunnels stays yours. You allow us to carry it
        so that the service can work, and for nothing else. You are responsible
        for having the right to share it and for securing the software you
        expose. Our <Link href="/privacy">privacy policy</Link> explains what we
        store.
      </p>

      <h2>Acceptable use</h2>
      <p>
        You must follow the{" "}
        <Link href="/acceptable-use">acceptable use policy</Link>. It applies to
        everyone in your team and to everything your tunnels serve.
      </p>

      <h2>Plans and payment</h2>
      <ul>
        <li>
          Tunnels need a paid plan. Current prices and limits are on the{" "}
          {hostedSite ? <Link href="/pricing">pricing page</Link> : "pricing page"}. Prices are in Indian rupees
          and do not include GST.
        </li>
        <li>
          Plans renew every month or every year, whichever you chose, until you
          cancel. Payments are collected by Razorpay.
        </li>
        <li>
          If your team reaches its monthly data limit, tunnels pause until your
          next month starts. We do not charge extra for going over.
        </li>
        <li>
          If a payment fails, we email the owner. If it is still unpaid after 7
          days, tunnels pause until it is paid. We do not delete your team for a
          failed payment.
        </li>
        <li>
          A plan is for one person on Solo and up to {PLANS.team.people} people
          on Team.
        </li>
        <li>
          We will email the owner at least 30 days before a price rise. It
          applies from the next renewal after that, and you can cancel before
          then.
        </li>
      </ul>

      <h2>Cancelling and refunds</h2>
      <p>
        The owner can cancel at any time from Billing. The plan keeps working
        until the end of the period already paid for. The{" "}
        <Link href="/refunds">refund policy</Link> explains when we return a
        payment.
      </p>

      <h2>Deleting a team</h2>
      <p>
        Deleting a team stops its tunnels, keys and billing at once, and removes
        its connection history and open invites. We delete its other data after
        30 days. Until then, write to <SupportEmail /> if you want the team back.
        We keep subscription and invoice records for longer, as the{" "}
        <Link href="/privacy">privacy policy</Link> explains.
      </p>

      <h2>Suspension</h2>
      <p>
        We may suspend a tunnel or a team that breaks these terms, puts other
        people or the service at risk, or that the law requires us to stop. We
        will tell the owner why, before we act when that is safe and lawful. You
        can ask us to look again by writing to <SupportEmail />.
      </p>

      <h2>Availability and changes</h2>
      <p>
        We work to keep Portr running, but we do not promise that it will always
        be available. Updates can briefly disconnect tunnels. Do not rely on a
        tunnel for anything where a failure could harm people or property. We
        may change or remove features. If we close the service, we will give you
        at least 30 days’ notice and refund the unused part of your plan.
      </p>

      <h2>Limits on our responsibility</h2>
      <p>
        The service is provided as it is. As far as the law allows, we are not
        responsible for indirect losses such as lost profit or lost data, and
        our total responsibility for any claim is limited to what you paid us in
        the 12 months before it. Nothing here removes rights that the law says
        cannot be removed.
      </p>

      <h2>Law and disputes</h2>
      <p>
        Indian law applies to these terms. Please write to us first, because
        most problems can be solved that way. If not, the courts in{" "}
        {companyFact("courtCity")} will decide the dispute.
      </p>

      <h2>Changes to these terms</h2>
      <p>
        We will email team owners at least 30 days before an important change.
        If you keep using Portr after it takes effect, you accept the new terms.
      </p>

      <h2>Contact</h2>
      <p>
        Write to <SupportEmail /> or see the <Link href="/contact">contact page</Link>.
      </p>
    </LegalPage>
  );
}
