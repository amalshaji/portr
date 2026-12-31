import type { Metadata } from "next";
import type { ReactNode } from "react";
import { assertCompanyFacts, companyFact } from "@/lib/company";
import { Site } from "../site";

export function legalMetadata(
  title: string,
  path: string,
  description: string,
): Metadata {
  const url = `https://portr.dev${path}`;
  return {
    title: { absolute: `${title} | Portr` },
    description,
    alternates: { canonical: url },
    openGraph: { title, description, url, images: "/og.png" },
  };
}

export function SupportEmail() {
  const email = companyFact("supportEmail");
  return email.startsWith("[") ? email : <a href={`mailto:${email}`}>{email}</a>;
}

export function LegalPage({
  title,
  intro,
  updated,
  children,
}: {
  title: string;
  intro: ReactNode;
  updated: string;
  children: ReactNode;
}) {
  assertCompanyFacts();

  return (
    <Site>
      <article className="portr-site__wrap portr-site__legal py-14 sm:py-20">
        <h1>{title}</h1>
        <p className="portr-site__legal-intro">{intro}</p>
        <p className="text-sm text-muted-foreground">Last updated {updated}</p>
        {children}
      </article>
    </Site>
  );
}
