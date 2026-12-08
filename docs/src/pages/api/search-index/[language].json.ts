import type { APIRoute } from 'astro';
import { defaultLanguage, languages } from '@/lib/i18n';
import { createSearchServer } from '@/lib/search';

export function getStaticPaths() {
  return languages
    .filter((language) => language !== defaultLanguage)
    .map((language) => ({ params: { language } }));
}

export const GET: APIRoute = ({ params }) => createSearchServer(params.language!).staticGET();
