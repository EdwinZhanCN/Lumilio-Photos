// web/'s Edited (collections/flows/edited): the assets with a saved Studio
// edit, whichever device made it, as cover tiles that reopen them in Studio,
// each captioned with when (web/'s relative Timestamp), a page at a time. The
// list is the Server's and follows the browse scope.
import { effect, signal, untracked } from "nsh";
import { t } from "nsh/i18n";
import { PageHeader, TablePage } from "../../../components/page";
import { CollectionState, CoverTile, EmptyState, TileList, type CollectionStatus } from "../../../components/collection";
import { assetUrls } from "../../../lib/assets";
import { useBreadcrumbs } from "../../../lib/breadcrumbs";
import { formatRelativeTime, toDate } from "../../../components/ledger";
import { browseRepositoryId, effectiveLanguage } from "../../../lib/preferences";
import { localizeAPIProblem } from "../../../lib/problem";
import { ScopeSelect } from "../../repositories";
import { studioPath } from "../../studio";
import { loadEdited, type EditedAsset } from "./edited";

const PAGE = 60;

export function EditedPage(props: { navigate: (path: string) => void }) {
  useBreadcrumbs(() => [{ label: t("collections.sections.utilities"), to: "/collections/utilities" }, { label: t("collections.utilities.edited.title") }]);
  const edits = signal<EditedAsset[] | null>(null);
  const total = signal(0);
  const failure = signal("");
  const more = signal<"idle" | "pending" | "error">("idle");
  // Only the latest list counts: a new scope supersedes a page in flight.
  let generation = 0;
  async function load(offset: number) {
    const mine = offset === 0 ? ++generation : generation;
    if (offset > 0) more.set("pending");
    try {
      const page = await loadEdited(browseRepositoryId() ?? undefined, offset, PAGE);
      if (mine !== generation) return;
      const before = offset === 0 ? [] : (edits() ?? []);
      const seen = new Set(before.map((edit) => edit.asset_id));
      const fresh = page.assets.filter((edit) => !seen.has(edit.asset_id));
      edits.set([...before, ...fresh]);
      // A page that brings nothing new is the end, whatever moved meanwhile.
      total.set(fresh.length > 0 ? page.total : before.length);
      failure.set("");
      more.set("idle");
    } catch (error) {
      if (mine !== generation) return;
      if (offset > 0) more.set("error");
      else failure.set(localizeAPIProblem(error, t("home.errors.unknown")));
    }
  }
  effect(() => {
    browseRepositoryId();
    untracked(() => {
      edits.set(null);
      more.set("idle");
      void load(0);
    });
  });
  const when = (iso: string) => {
    const date = toDate(iso);
    return date ? formatRelativeTime(date, effectiveLanguage()) : "";
  };
  const title = () => t("collections.utilities.edited.title");
  const status = (): CollectionStatus => (failure() ? "error" : edits() === null ? "loading" : edits()!.length === 0 ? "empty" : "ready");
  return (
    <TablePage header={<PageHeader title={title()} count={edits() ? total() : undefined} facts={t("collections.edited.facts")} actions={<ScopeSelect />} />}>
      <CollectionState
        status={status()}
        empty={<EmptyState icon="edited" title={t("collections.edited.emptyTitle")} sentence={t("collections.edited.emptySentence")} />}
        error={{ message: failure(), onRetry: () => void load(0) }}
      >
        <TileList
          label={title()}
          testID="edited-grid"
          each={edits() ?? []}
          keyOf={(edit) => edit.asset_id}
          hasMore={(edits()?.length ?? 0) < total()}
          moreStatus={more()}
          onLoadMore={() => void load(edits()?.length ?? 0)}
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
