import { createFromSource } from 'fumadocs-core/search/server';
import { getStructuredData, source } from '@/lib/source';

/**
 * One static search index per language, so a reader downloads only the pages of the language
 * they are browsing. Untranslated pages are indexed in English under the language's URLs.
 */
export function createSearchServer(language: string) {
  const pages = Object.create(source, {
    getPages: { value: () => source.getPages(language) },
    _i18n: { value: undefined },
  }) as typeof source;

  return createFromSource(pages, {
    buildIndex(page) {
      return {
        id: page.url,
        title: page.data.title,
        description: page.data.description,
        structuredData: getStructuredData(page.data._raw),
        url: page.url,
      };
    },
  });
}

