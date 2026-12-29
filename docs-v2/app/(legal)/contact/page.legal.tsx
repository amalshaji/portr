import {
  LegalPage,
  legalMetadata,
  SupportEmail,
} from "@/components/site/legal/legal-page";
import { companyFact } from "@/lib/company";
import { REPO_URL } from "@/lib/hosted";

export const metadata = legalMetadata(
  "About and contact",
  "/contact",
  "Who runs Portr and how to reach us.",
);

export default function ContactPage() {
  return (
    <LegalPage
      title="About and contact"
      updated="29 December 2026"
      intro="Portr gives software running on your computer a public address, so you can share it with your team, a client or a webhook. It is open source, and you can use our hosted version or run your own server."
    >
      <h2>Get help</h2>
      <p>
        Email <SupportEmail /> about your account, billing, privacy or a harmful
        address. For bugs and general questions, open an issue on{" "}
        <a href={`${REPO_URL}/issues`}>GitHub</a>. Issues are public, so leave
        out private details.
      </p>

      <h2>Who runs Portr</h2>
      <ul>
        <li>Business: {companyFact("legalName")}</li>
        <li>Address: {companyFact("address")}</li>
        <li>Phone: {companyFact("phone")}</li>
        <li>
          Email: <SupportEmail />
        </li>
      </ul>

      <h2>Complaints</h2>
      <p>
        Our grievance officer is {companyFact("grievanceOfficer")}. Write to{" "}
        <SupportEmail /> with “Complaint” in the subject. We confirm that we
        received it within 48 hours and aim to settle it within one month.
      </p>
    </LegalPage>
  );
}
