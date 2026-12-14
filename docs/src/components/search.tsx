'use client';
import {
  SearchDialog,
  SearchDialogClose,
  SearchDialogContent,
  SearchDialogHeader,
  SearchDialogIcon,
  SearchDialogInput,
  SearchDialogList,
  SearchDialogOverlay,
  type SharedProps,
} from 'fumadocs-ui/components/dialog/search';
import { useDocsSearch } from 'fumadocs-core/search/client';
import { useI18n } from 'fumadocs-ui/contexts/i18n';
import { staticClient } from 'fumadocs-core/search/client/orama-static';

export default function DocsSearchDialog(props: SharedProps) {
  // Each language has its own exported index; English keeps the original `/api/search` route.
  const { locale } = useI18n();
  const from = !locale || locale === 'en' ? '/api/search' : `/api/search-index/${locale}.json`;
  const { search, setSearch, query } = useDocsSearch({ client: staticClient({ from }) });
  return (
    <SearchDialog search={search} onSearchChange={setSearch} isLoading={query.isLoading} {...props}>
      <SearchDialogOverlay />
      <SearchDialogContent>
        <SearchDialogHeader>
          <SearchDialogIcon />
          <SearchDialogInput />
          <SearchDialogClose />
        </SearchDialogHeader>
        <SearchDialogList items={query.data !== 'empty' ? query.data : null} />
      </SearchDialogContent>
    </SearchDialog>
  );
}
