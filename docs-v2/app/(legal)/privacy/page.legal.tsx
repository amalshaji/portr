import Link from "next/link";
import {
  LegalPage,
  legalMetadata,
  SupportEmail,
} from "@/components/site/legal/legal-page";
import { companyFact } from "@/lib/company";

export const metadata = legalMetadata(
  "Privacy policy",
  "/privacy",
  "What the hosted Portr service stores about you, why, for how long, and what you can ask us to do with it.",
);

export default function PrivacyPage() {
  return (
    <LegalPage
      title="Privacy policy"
      updated="28 December 2026"
      intro="Portr stores what it needs to sign you in, run your tunnels and bill your team. It does not store what passes through your tunnels, and we do not sell personal data."
    >
      <p>
        This policy covers portr.dev and the hosted service at app.portr.dev and
        portr.space, run by {companyFact("legalName")}. If someone else runs the
        Portr server you use, ask them about their policy.
      </p>

      <h2>What we store and why</h2>
      <ul>
        <li>
          <b>Your account:</b> your name, email address, profile picture and the
          ways you sign in. We use them to recognise you and to contact you about
          your account.
        </li>
        <li>
          <b>Your team:</b> its name, members, roles, invites, reserved
          subdomains, custom domains and settings. We use them to run the team.
        </li>
        <li>
          <b>Tunnel records:</b> who opened which address, and when it started
          and ended. We use them to show your history and to look into abuse.
        </li>
        <li>
          <b>Traffic numbers:</b> how many requests an address received, how many
          failed, how long they took and how much data they used. We use them for
          your charts and your plan’s limits.
        </li>
        <li>
          <b>Billing:</b> your plan, invoices and payment status. Razorpay
          handles the payment itself. We never see your full card details.
        </li>
        <li>
          <b>Server logs:</b> IP addresses and technical details of requests to
          the dashboard and of failures. We use them to keep the service secure
          and to fix problems.
        </li>
        <li>
          <b>Messages:</b> what you write to us, so that we can help.
        </li>
      </ul>

      <h2>What passes through your tunnels</h2>
      <p>
        Traffic passes through our servers to reach your computer. We do not save
        its contents. The request inspector saves requests on the computer that
        runs the tunnel, not on our servers.
      </p>
      <p>
        If you visit an address that someone else opened with Portr, that person
        or team decides what happens to the information you give them. Ask them
        about it, or <Link href="/acceptable-use">report the address</Link> if it
        looks harmful.
      </p>

      <h2>Signing in with Google or GitHub</h2>
      <p>
        If you choose Google or GitHub, we receive your name, email address,
        profile picture and account ID from them. We use these only to create
        your account, sign you in and show who you are to your team. We do not
        get access to your Gmail, Google Drive or other Google data, and we do
        not use Google data for advertising or share it for any other purpose.
      </p>

      <h2>Cookies and website statistics</h2>
      <p>
        We use cookies only to keep you signed in, including on tunnels limited
        to your team. This website counts visits with Simple Analytics, which
        does not use cookies or follow you between sites.
      </p>

      <h2>Who we share it with</h2>
      <p>
        We share only what each of these companies needs to provide its part of
        the service:
      </p>
      <ul>
        <li>DigitalOcean runs our servers and database, in Bangalore, India.</li>
        <li>Cloudflare provides our website hosting and domain records.</li>
        <li>Razorpay takes payments.</li>
        <li>{companyFact("emailProvider")} sends our emails.</li>
        <li>
          {companyFact("backupProvider")} stores encrypted copies of the
          database.
        </li>
      </ul>
      <p>
        Some of these companies may handle data outside India. We also share data
        when the law requires it. People in your team can see your name, email
        address, role and tunnels.
      </p>

      <h2>How long we keep it</h2>
      <ul>
        <li>Your account: until you ask us to delete it.</li>
        <li>
          A deleted team: its connection history and open invites are removed at
          once. The rest, except the payment records below, is removed after 30
          days, so that we can restore the team if deleting it was a mistake.
        </li>
        <li>Tunnel records: 90 days after the tunnel closes.</li>
        <li>Server logs: up to 30 days.</li>
        <li>Database backups: up to 30 days.</li>
        <li>
          Subscription and invoice records: {companyFact("billingRecordsPeriod")},
          even if the team is deleted. We keep them because payments have to stay
          on record for tax and accounting.
        </li>
      </ul>

      <h2>Your choices</h2>
      <p>
        You can ask for a copy of your data, correct it, delete it, or withdraw
        your permission for us to use it. Some of this ends your account, because
        Portr cannot sign you in without an email address. Write to{" "}
        <SupportEmail />, and we will answer within 30 days. If you are not happy
        with the answer, contact our grievance officer,{" "}
        {companyFact("grievanceOfficer")}, at the same address. You may also
        complain to the Data Protection Board of India.
      </p>

      <h2>Security</h2>
      <p>
        Connections to Portr are encrypted, and access to our servers and
        database is restricted. If a breach affects your data, we will tell you
        without delay what happened, what it could mean for you and what we are
        doing about it.
      </p>

      <h2>Children</h2>
      <p>Portr accounts are for people aged 18 and over.</p>

      <h2>Changes</h2>
      <p>
        We will update this page when something changes, and email team owners
        about important changes before they take effect.
      </p>
    </LegalPage>
  );
}
