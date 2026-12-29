export const LEGAL_PAGES = [
  ["Terms", "/terms"],
  ["Privacy", "/privacy"],
  ["Refunds", "/refunds"],
  ["Acceptable use", "/acceptable-use"],
  ["Contact", "/contact"],
] as const;

export const hostedSite = process.env.PORTR_HOSTED_SITE === "true";
export const legalPages =
  hostedSite || process.env.PORTR_LEGAL_PAGES === "true";
