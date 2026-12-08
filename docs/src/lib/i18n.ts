import { defineI18n } from 'fumadocs-core/i18n';
import { defineI18nUI } from 'fumadocs-ui/i18n';

/**
 * Documentation languages. English is the source of truth and is served without a URL prefix;
 * every other language is served under `/<code>/` and falls back to English page by page.
 */
export const languages = ['en', 'zh', 'ru', 'it', 'es', 'pt', 'fr', 'de', 'ja', 'ko'] as const;
export type Language = (typeof languages)[number];
export const defaultLanguage: Language = 'en';

/** BCP 47 tags for `<html lang>` and `hreflang` where the URL code is not specific enough. */
const htmlLangOverrides: Partial<Record<Language, string>> = { zh: 'zh-CN', pt: 'pt-BR' };
export const htmlLang = (language: string): string => htmlLangOverrides[language as Language] ?? language;

export const isLanguage = (value: string | undefined): value is Language =>
  languages.includes(value as Language);

export const i18n = defineI18n({
  languages: [...languages],
  defaultLanguage,
  hideLocale: 'default-locale',
  // Locales are assigned explicitly in `source.ts`; English stays at the content root.
  parser: 'none',
});

type UIStrings = Record<string, string> & { displayName?: string; untranslatedNotice?: string };

const uiModules = import.meta.glob<UIStrings>('../i18n/ui/*.json', { eager: true, import: 'default' });
const uiStrings = Object.fromEntries(
  Object.entries(uiModules).map(([file, strings]) => [file.match(/([^/]+)\.json$/)![1], strings]),
) as Partial<Record<Language, UIStrings>>;

export const i18nUI = defineI18nUI(i18n, uiStrings);

export function untranslatedNotice(language: string): string {
  return uiStrings[language as Language]?.untranslatedNotice ?? uiStrings.en!.untranslatedNotice!;
}

const nonPagePrefixes = ['/api/', '/examples/', '/schemas/', '/raw/', '/og/'];

/** Prefix an internal documentation link with the active language. */
export function localizeHref(href: string | undefined, language: string): string | undefined {
  if (!href || language === defaultLanguage) return href;
  if (!href.startsWith('/') || href.startsWith('//')) return href;
  if (nonPagePrefixes.some((prefix) => href.startsWith(prefix))) return href;
  const [pathname, suffix = ''] = href.split(/(?=[?#])/, 2);
  if (/\.[a-z0-9]+$/i.test(pathname)) return href;
  if (isLanguage(pathname.split('/')[1])) return href;
  return `/${language}${pathname === '/' ? '' : pathname}${suffix}`;
}
