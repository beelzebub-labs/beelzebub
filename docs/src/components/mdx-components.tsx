import defaultMdxComponents from 'fumadocs-ui/mdx';
import type { ComponentProps } from 'react';
import { defaultLanguage, localizeHref } from '@/lib/i18n';

const { a: Anchor, Card } = defaultMdxComponents;

/**
 * MDX components for one language. Internal links are written once, without a language prefix,
 * and resolved here so that untranslated pages keep readers inside their language.
 */
export function createMdxComponents(language: string) {
  if (language === defaultLanguage) return defaultMdxComponents;
  return {
    ...defaultMdxComponents,
    a: (props: ComponentProps<typeof Anchor>) => <Anchor {...props} href={localizeHref(props.href, language)} />,
    Card: (props: ComponentProps<typeof Card>) => <Card {...props} href={localizeHref(props.href, language)} />,
  };
}
