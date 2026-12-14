import type { StaticSource } from 'fumadocs-core/source';
import { loader } from 'fumadocs-core/source';
import { type CollectionEntry, getCollection } from 'astro:content';
import * as path from 'node:path';
import { structure, type StructuredData } from 'fumadocs-core/mdx-plugins';
import { defaultLanguage, i18n, isLanguage } from '@/lib/i18n';

export const source = loader({
  source: await createSource(),
  baseUrl: '/',
  i18n,
});

type DocsEntry = CollectionEntry<'docs'> | CollectionEntry<'docsI18n'>;

export function getStructuredData(entry: DocsEntry): StructuredData {
  return structure(entry.body ?? '');
}

export function getPageImageUrl(page: (typeof source)['$inferPage']): string {
  const segments = [...page.slugs, 'image.webp'];
  return '/' + ['og', 'docs', ...segments].filter(Boolean).join('/');
}

async function createSource() {
  const out: StaticSource<{
    metaData: CollectionEntry<'meta'>['data'];
    /** `_locale` is the language the content is written in, which differs from the page locale on fallback. */
    pageData: CollectionEntry<'docs'>['data'] & { _raw: DocsEntry; _locale: string };
  }> = { files: [] };

  for (const page of await getCollection('docs')) {
    out.files.push({
      type: 'page',
      path: path.relative('content/docs', page.filePath!),
      locale: defaultLanguage,
      data: { ...page.data, _raw: page, _locale: defaultLanguage },
    });
  }

  for (const meta of await getCollection('meta')) {
    out.files.push({
      type: 'meta',
      path: path.relative('content/docs', meta.filePath!),
      locale: defaultLanguage,
      data: meta.data,
    });
  }

  for (const page of await getCollection('docsI18n')) {
    const { locale, file } = splitLocale(page.filePath!);
    out.files.push({ type: 'page', path: file, locale, data: { ...page.data, _raw: page, _locale: locale } });
  }

  for (const meta of await getCollection('metaI18n')) {
    const { locale, file } = splitLocale(meta.filePath!);
    out.files.push({ type: 'meta', path: file, locale, data: meta.data });
  }

  return out;
}

function splitLocale(filePath: string) {
  const [locale, ...rest] = path.relative('content/i18n', filePath).split(path.sep);
  if (!isLanguage(locale) || locale === defaultLanguage) {
    throw new Error(`content/i18n/${locale} is not a configured translation language (see src/lib/i18n.ts)`);
  }
  return { locale, file: rest.join('/') };
}
