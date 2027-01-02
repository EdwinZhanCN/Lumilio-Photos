// web/'s Edited (collections/flows/edited): the assets with a saved Studio
// edit, whichever device made it, as cover tiles that reopen them in Studio,
// each captioned with when (web/'s relative Timestamp), a page at a time. The
// list is the Server's and follows the browse scope.
import { effect, untracked } from "nsh";
import { t } from "nsh/i18n";
import { PageHeader, TablePage } from "../../../components/page";
import { CollectionState, CoverTile, EmptyState, TileList } from "../../../components/collection";
import { assetUrls } from "../../../lib/assets";
import { useBreadcrumbs } from "../../../lib/breadcrumbs";
import { formatRelativeTime, toDate } from "../../../components/ledger";
import { browseRepositoryId, effectiveLanguage } from "../../../lib/preferences";
import { onLibraryChange } from "../../../lib/libraryVersion";
import { byOffset, createPagedList } from "../../../lib/pagedList";
import { localizeAPIProblem } from "../../../lib/problem";
import { ScopeSelect } from "../../repositories";
import { studioPath } from "../../studio";
import { loadEdited, type EditedAsset } from "./edited";

const PAGE = 60;

export function EditedPage(props: { navigate: (path: string) => void }) {
  useBreadcrumbs(() => [{ label: t("collections.sections.utilities"), to: "/collections/utilities" }, { label: t("collections.utilities.edited.title") }]);
  const edits = createPagedList({
    size: PAGE,
    read: byOffset((offset, limit) => loadEdited(browseRepositoryId() ?? undefined, offset, limit).then((page) => ({ items: page.assets, total: page.total }))),
    key: (edit: EditedAsset) => edit.asset_id,
    failed: (error) => localizeAPIProblem(error, t("home.errors.unknown")),
  });
  effect(() => {
    browseRepositoryId();
    untracked(() => {
      edits.clear();
      void edits.start();
    });
  });
  onLibraryChange(() => void edits.again());
  const when = (iso: string) => {
    const date = toDate(iso);
    return date ? formatRelativeTime(date, effectiveLanguage()) : "";
  };
  const title = () => t("collections.utilities.edited.title");
  return (
    <TablePage header={<PageHeader title={title()} count={edits.items() ? edits.total() : undefined} facts={t("collections.edited.facts")} actions={<ScopeSelect />} />}>
      <CollectionState
        status={edits.status()}
        empty={<EmptyState icon="edited" title={t("collections.edited.emptyTitle")} sentence={t("collections.edited.emptySentence")} />}
        error={{ message: edits.failure(), onRetry: () => void edits.start() }}
      >
        <TileList
          label={title()}
          testID="edited-grid"
          each={edits.items() ?? []}
          keyOf={(edit) => edit.asset_id}
          hasMore={edits.hasMore()}
          moreStatus={edits.moreStatus()}
          onLoadMore={() => void edits.more()}
        >
          {(edit) => (
            <CoverTile
              onPress={() => props.navigate(studioPath(edit().asset_id))}
              cover={assetUrls.thumbnail(edit().asset_id, "medium")}
              title={edit().original_filename}
              caption={when(edit().edited_at)}
            />
          )}
        </TileList>
      </CollectionState>
    </TablePage>
  );
}
