import { useState } from "react";
import { Button, ConfirmDialog } from "@lumilio/ui";
import { PageHeader, TablePage } from "@/components/page";
import { CoverTile, EmptyState, TileGrid } from "@/components/collection";
import { Timestamp } from "@/components/ledger";
import { useBreadcrumbs } from "@/components/breadcrumbs";
import { studioPath, useRecentEdits } from "@/features/studio";
import { assetUrls } from "@/lib/assets/assetUrls";
import { useI18n } from "@/lib/i18n";

/**
 * Edited: the assets last edited in Studio. The Server keeps no list of edits, so
 * this is the browser's own record and the page says so.
 */
export default function Edited() {
  const { t } = useI18n();
  const { edits, clear } = useRecentEdits();
  const [confirming, setConfirming] = useState(false);
  const title = t("collections.utilities.edited.title", "Edited");

  useBreadcrumbs([
    { label: t("collections.sections.utilities", "Utilities"), to: "/collections/utilities" },
    { label: title },
  ]);

  return (
    <TablePage
      header={
        <PageHeader
          title={title}
          count={edits.length}
          facts={t("collections.edited.facts", "Edits made in this browser.")}
          actions={
            edits.length > 0 ? (
              <Button variant="ghost" size="sm" onClick={() => setConfirming(true)}>
                {t("collections.edited.clear", "Clear list")}
              </Button>
            ) : undefined
          }
        />
      }
    >
      {edits.length === 0 ? (
        <EmptyState
          icon="edited"
          title={t("collections.edited.emptyTitle", "No edits yet")}
          sentence={t(
            "collections.edited.emptySentence",
            "Assets you edit in Studio in this browser appear here.",
          )}
        />
      ) : (
        <TileGrid aria-label={title}>
          {edits.map((edit) => (
            <div key={edit.assetId} role="listitem">
              <CoverTile
                to={studioPath(edit.assetId)}
                cover={assetUrls.getThumbnailUrl(edit.assetId, "medium")}
                title={edit.name}
                caption={<Timestamp value={edit.editedAt} />}
              />
            </div>
          ))}
        </TileGrid>
      )}
      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={t("collections.edited.clearTitle", "Clear the list of edits?")}
        description={t(
          "collections.edited.clearDescription",
          "The list is forgotten by this browser. Your assets and their edits are not changed.",
        )}
        confirmLabel={t("collections.edited.clearConfirm", "Clear list")}
        tone="danger"
        onConfirm={() => {
          clear();
          setConfirming(false);
        }}
      />
    </TablePage>
  );
}
