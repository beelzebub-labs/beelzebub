import type { APIRoute } from 'astro';
import { defaultLanguage } from '@/lib/i18n';
import { createSearchServer } from '@/lib/search';

const server = createSearchServer(defaultLanguage);

export const GET: APIRoute = () => server.staticGET();
