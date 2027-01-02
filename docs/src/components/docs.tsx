import { DocsLayout } from 'fumadocs-ui/layouts/docs';
import { DocsPage, type DocsPageProps } from 'fumadocs-ui/page';
import type { Root } from 'fumadocs-core/page-tree';
import type { ReactNode } from 'react';
import { navigate } from 'astro:transitions/client';
import { RootProvider } from 'fumadocs-ui/provider/astro';
import type { RootProviderProps } from 'fumadocs-ui/provider/base';
import type { AstroProviderProps } from 'fumadocs-core/framework/astro';
import { Logo } from './logo';
import SearchDialog from './search';

export function Docs({
  tree,
  children,
  pathname,
  params,
  page,
  i18n,
}: {
  tree: Root;
  children: ReactNode;
  pathname: string;
  params: AstroProviderProps['params'];
  page?: DocsPageProps;
  /** Active language, UI strings, and the languages offered by the switcher. */
  i18n?: RootProviderProps['i18n'];
}) {
  const home = i18n?.locale && i18n.locale !== i18n.defaultLanguage ? `/${i18n.locale}` : '/';
  return (
    <RootProvider pathname={pathname} params={params} navigate={navigate} search={{ SearchDialog }} i18n={i18n}>
      <DocsLayout
        tree={tree}
        nav={{
          url: home,
          title: (
            <span className="flex items-center gap-2.5">
              <Logo className="h-6 w-auto shrink-0" />
              <span className="text-base font-bold tracking-tight [font-stretch:112%]">Beelzebub</span>
            </span>
          ),
        }}
        githubUrl="https://github.com/beelzebub-labs/beelzebub"
      >
        <DocsPage {...page}>{children}</DocsPage>
      </DocsLayout>
    </RootProvider>
  );
}
