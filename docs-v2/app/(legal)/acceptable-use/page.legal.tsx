import {
  LegalPage,
  legalMetadata,
  SupportEmail,
} from "@/components/site/legal/legal-page";
import { REPORT_ABUSE_URL } from "@/lib/hosted";
import { hostedSite } from "@/lib/legal-pages";

export const metadata = legalMetadata(
  "Acceptable use policy",
  "/acceptable-use",
  "What you may not do with Portr tunnels, and how to report one that is being misused.",
);

export default function AcceptableUsePage() {
  return (
    <LegalPage
      title="Acceptable use policy"
      updated="28 December 2026"
      intro="Portr is for sharing software you are building or running. These rules protect visitors, other customers and the addresses everyone shares."
    >
      <h2>Report a harmful address</h2>
      <p>
        {hostedSite ? (
          <>
            Use the <a href={REPORT_ABUSE_URL}>report form</a>, or write to{" "}
            <SupportEmail />,
          </>
        ) : (
          <>
            Write to <SupportEmail />
          </>
        )}{" "}
        with the full address and what you saw. If you write, a screenshot
        helps. Please don’t send passwords or other private details.
      </p>

      <h2>What is not allowed</h2>
      <ul>
        <li>
          Pretending to be another person, company or website, or collecting
          passwords, codes or payment details by deception.
        </li>
        <li>
          Spreading malware, or controlling computers without permission.
        </li>
        <li>
          Attacking, overloading or scanning systems without the owner’s
          permission.
        </li>
        <li>
          Running an open proxy, VPN, anonymity service or anything that lets the
          public send their own traffic through Portr.
        </li>
        <li>Sending spam, or hosting pages that spam links to.</li>
        <li>
          Anything illegal, including material that sexually exploits children,
          threats, and content you have no right to share.
        </li>
        <li>Mining cryptocurrency through a tunnel.</li>
        <li>
          Getting around plan limits, for example with several teams, or
          reselling Portr without our written agreement.
        </li>
        <li>
          Trying to reach another team’s tunnels or data, or Portr’s own systems.
          If you find a security problem, tell us privately and don’t use it.
        </li>
      </ul>

      <h2>What we do about it</h2>
      <p>
        We may close a tunnel, block an address or suspend a team. For phishing,
        malware and other urgent harm, we act first and explain afterwards. We
        report crimes when the law requires it. Suspended teams do not get a
        refund.
      </p>
      <p>
        If we got it wrong, the team owner can write to <SupportEmail /> and we
        will look again.
      </p>
    </LegalPage>
  );
}
