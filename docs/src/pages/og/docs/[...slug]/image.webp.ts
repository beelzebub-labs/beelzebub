import type { APIRoute } from 'astro';
import { readFile } from 'node:fs/promises';
import { ImageResponse } from 'takumi-js/response';
import { source } from '@/lib/source';
import { defaultLanguage } from '@/lib/i18n';
import { SocialCard } from '@/components/social-card';

// Open Graph images are rendered once, from the English page, and shared by every language.

const asset = (path: string) => readFile(new URL(`public/${path}`, `file://${process.cwd()}/`));
const fonts = await Promise.all([
  asset('fonts/archivo-latin.woff2').then((data) => ({ name: 'Archivo', data })),
  asset('fonts/ibm-plex-mono-500-latin.woff2').then((data) => ({ name: 'IBM Plex Mono', data, weight: 500 as const })),
]);
const print = `data:image/png;base64,${(await asset('brand/beelzebub@2x.png')).toString('base64')}`;

export function getStaticPaths() {
  return source.getPages(defaultLanguage).map((page) => ({
    params: { slug: page.slugs.length > 0 ? page.slugs.join('/') : undefined },
  }));
}

export const GET: APIRoute = ({ params }) => {
  const page = source.getPage(params.slug?.split('/').filter(Boolean) ?? []);
  if (!page) return new Response(undefined, { status: 404 });
  return new ImageResponse(SocialCard({
    title: page.slugs.length > 0 ? page.data.title : 'Beelzebub',
    description: page.data.description,
    print,
  }), { width: 1200, height: 630, format: 'webp', quality: 75, fonts });
};
