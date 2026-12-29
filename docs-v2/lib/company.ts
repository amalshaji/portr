/**
 * Facts about the business that runs hosted Portr. A missing one shows as
 * [bracketed] text on the legal pages, and stops a production build.
 */
export const COMPANY: Record<
  | "legalName"
  | "address"
  | "courtCity"
  | "phone"
  | "supportEmail"
  | "grievanceOfficer"
  | "emailProvider"
  | "backupProvider"
  | "billingRecordsPeriod",
  string | null
> = {
  legalName: null,
  address: null,
  courtCity: null,
  phone: null,
  supportEmail: "support@portr.dev",
  grievanceOfficer: null,
  emailProvider: "Resend",
  backupProvider: null,
  // A tax adviser has to confirm how long.
  billingRecordsPeriod: null,
};

const labels: Record<keyof typeof COMPANY, string> = {
  legalName: "legal name",
  address: "postal address",
  courtCity: "city",
  phone: "phone number",
  supportEmail: "support email",
  grievanceOfficer: "grievance officer’s name",
  emailProvider: "email provider",
  backupProvider: "backup provider",
  billingRecordsPeriod: "period to be confirmed",
};

export const companyFact = (key: keyof typeof COMPANY) =>
  COMPANY[key] ?? `[${labels[key]}]`;

export function assertCompanyFacts() {
  const production =
    process.env.CF_PAGES === "1" && process.env.CF_PAGES_BRANCH === "main";
  const missing = Object.entries(COMPANY)
    .filter(([, value]) => !value)
    .map(([key]) => key);
  if (production && missing.length > 0) {
    throw new Error(
      `Fill in lib/company.ts before publishing the legal pages: ${missing.join(", ")}`,
    );
  }
}
