import { docs } from '@/.source';
import { loader } from 'fumadocs-core/source';
import { hostedSite } from '@/lib/legal-pages';

const all = docs.toFumadocsSource();
const files = typeof all.files === 'function' ? all.files() : all.files;

/** The help for hosted Portr is published together with its landing page. */
const published = hostedSite
  ? files
  : files.filter((file) => !file.path.startsWith('hosted/'));

// See https://fumadocs.vercel.app/docs/headless/source-api for more info
export const source = loader({
  // it assigns a URL to your pages
  baseUrl: '/docs',
  source: { ...all, files: published },
});
