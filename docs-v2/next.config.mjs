import { createMDX } from "fumadocs-mdx/next";

const withMDX = createMDX();

// The website for hosted Portr stays unpublished until launch. Set
// PORTR_HOSTED_SITE=true at build time to swap today's landing page for the
// hosted one and add the pricing page. Pages named *.hosted.tsx exist only
// with it on, and *.selfhosted.tsx only with it off.
const hostedSite = process.env.PORTR_HOSTED_SITE === "true";

// The legal pages (*.legal.tsx) can go live before the hosted site.
const legalPages = hostedSite || process.env.PORTR_LEGAL_PAGES === "true";

/** @type {import('next').NextConfig} */
const config = {
  output: 'export',
  pageExtensions: [
    hostedSite ? "hosted.tsx" : "selfhosted.tsx",
    ...(legalPages ? ["legal.tsx"] : []),
    "tsx",
    "ts",
  ],
  reactStrictMode: true,
  experimental: {
    optimizePackageImports: ["fumadocs-ui", "geist"],
  },
  // Headers are not supported with static export
  // Remove headers() configuration for static export
};

export default withMDX(config);
