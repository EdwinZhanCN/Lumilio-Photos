// web/'s Edited (collections/flows/edited): the assets last opened or saved
// in Studio, as cover tiles that reopen them there, each captioned with when
// (web/'s relative Timestamp). The Server keeps no list of edits, so this is
// the device's own record and the page says so; Clear list forgets it
// without touching the assets or their edits.
import { signal } from "nsh";
import { t } from "nsh/i18n";
import { Button } from "lumilio-ui";
import { PageHeader, TablePage } from "../../../components/page";
import { CollectionState, CoverTile, EmptyState, TileList, type CollectionStatus } from "../../../components/collection";
import { ConfirmDialog } from "lumilio-ui/overlays";
import { assetUrls } from "../../../lib/assets";
import { useBreadcrumbs } from "../../../lib/breadcrumbs";
import { formatRelativeTime, toDate } from "../../../components/ledger";
import { effectiveLanguage } from "../../../lib/preferences";
import { clearRecentEdits, readRecentEdits, studioPath, type RecentEditRecord } from "../../studio";

export function EditedPage(props: { navigate: (path: string) => void }) {
  useBreadcrumbs(() => [{ label: t("collections.sections.utilities"), to: "/collections/utilities" }, { label: t("collections.utilities.edited.title") }]);
  const edits = signal<RecentEditRecord[] | null>(null);
  const confirming = signal(false);
  void readRecentEdits().then((list) => edits.set(list));
  const when = (iso: string) => {
    const date = toDate(iso);
    return date ? formatRelativeTime(date, effectiveLanguage()) : "";
  };
  const title = () => t("collections.utilities.edited.title");
  const status = (): CollectionStatus => (edits() === null ? "loading" : edits()!.length === 0 ? "empty" : "ready");
  return (
    <TablePage
      header={
        <PageHeader
          title={title()}
          count={edits()?.length}
          facts={t("collections.edited.facts")}
          actions={edits()?.length ? <Button variant="ghost" size="sm" label={t("collections.edited.clear")} onPress={() => confirming.set(true)} /> : undefined}
        />
      }
    >
      <CollectionState status={status()} empty={<EmptyState icon="edited" title={t("collections.edited.emptyTitle")} sentence={t("collections.edited.emptySentence")} />} error={{}}>
        <TileList label={title()} testID="edited-grid" each={edits() ?? []} keyOf={(edit) => edit.assetId}>
          {(edit) => (
            <CoverTile
              onPress={() => props.navigate(studioPath(edit().assetId))}
              cover={assetUrls.thumbnail(edit().assetId, "medium")}
              title={edit().name}
              caption={when(edit().editedAt)}
            />
          )}
        </TileList>
      </CollectionState>
      <ConfirmDialog
        open={confirming()}
        destructive
        title={t("collections.edited.clearTitle")}
        description={t("collections.edited.clearDescription")}
        confirmLabel={t("collections.edited.clearConfirm")}
        cancelLabel={t("common.cancel")}
        onConfirm={() => {
          void clearRecentEdits().then(() => edits.set([]));
          confirming.set(false);
        }}
        onClose={() => confirming.set(false)}
      />
    </TablePage>
  );
}
