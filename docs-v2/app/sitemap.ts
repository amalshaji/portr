import { hostedSite, LEGAL_PAGES, legalPages } from '@/lib/legal-pages';
import { source } from '@/lib/source';
import type { MetadataRoute } from 'next';

export const dynamic = 'force-static';

export default function sitemap(): MetadataRoute.Sitemap {
  const baseUrl = 'https://portr.dev';
  
  // Static pages
  const staticPages = [
    {
      url: baseUrl,
      lastModified: new Date(),
      changeFrequency: 'weekly' as const,
      priority: 1,
    },
    {
      url: `${baseUrl}/docs`,
      lastModified: new Date(),
      changeFrequency: 'weekly' as const,
      priority: 0.9,
    },
    ...(hostedSite
      ? [
          {
            url: `${baseUrl}/pricing`,
            lastModified: new Date(),
            changeFrequency: 'weekly' as const,
            priority: 0.9,
          },
        ]
      : []),
    ...(legalPages
      ? LEGAL_PAGES.map(([, path]) => ({
          url: `${baseUrl}${path}`,
          lastModified: new Date(),
          changeFrequency: 'monthly' as const,
          priority: 0.3,
        }))
      : []),
  ];

  // Dynamic documentation pages from Fumadocs source
  const docPages = source.getPages().map((page) => ({
    url: `${baseUrl}${page.url}`,
    lastModified: page.data.lastModified ? new Date(page.data.lastModified) : new Date(),
    changeFrequency: 'weekly' as const,
    priority: 0.8,
  }));

  return [...staticPages, ...docPages];
}
