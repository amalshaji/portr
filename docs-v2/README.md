# docs-v2

This is a Next.js application generated with
[Create Fumadocs](https://github.com/fuma-nama/fumadocs).

Run development server:

```bash
npm run dev
# or
pnpm dev
# or
yarn dev
```

Open http://localhost:3000 with your browser to see the result.

## Hosted site

The landing and pricing pages for hosted Portr are not published until launch.
Build with `PORTR_HOSTED_SITE=true` to include them. Without it, the site keeps
the self-hosted landing page and has no pricing page.

```bash
PORTR_HOSTED_SITE=true bun run dev

# Check both versions of the built site
bun run build && bun run test:site
PORTR_HOSTED_SITE=true bun run build && PORTR_HOSTED_SITE=true bun run test:site
```

Plan prices and limits live in `lib/plans.ts`.

The terms, privacy, refund, acceptable use and contact pages are part of the
hosted site. To publish them earlier, without the landing and pricing pages,
build with `PORTR_LEGAL_PAGES=true`. A production build of these pages fails
until every value in `lib/company.ts` is filled in.

## Explore

In the project, you can see:

- `lib/source.ts`: Code for content source adapter, [`loader()`](https://fumadocs.dev/docs/headless/source-api) provides the interface to access your content.
- `app/layout.config.tsx`: Shared options for layouts, optional but preferred to keep.

| Route                     | Description                                            |
| ------------------------- | ------------------------------------------------------ |
| `app/(home)`              | The route group for your landing page and other pages. |
| `app/docs`                | The documentation layout and pages.                    |
| `app/api/search/route.ts` | The Route Handler for search.                          |

### Fumadocs MDX

A `source.config.ts` config file has been included, you can customise different options like frontmatter schema.

Read the [Introduction](https://fumadocs.dev/docs/mdx) for further details.

## Learn More

To learn more about Next.js and Fumadocs, take a look at the following
resources:

- [Next.js Documentation](https://nextjs.org/docs) - learn about Next.js
  features and API.
- [Learn Next.js](https://nextjs.org/learn) - an interactive Next.js tutorial.
- [Fumadocs](https://fumadocs.vercel.app) - learn about Fumadocs
