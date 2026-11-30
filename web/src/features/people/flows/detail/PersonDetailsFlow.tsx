import { useCallback, useState } from "react";
import { useParams } from "react-router-dom";
import { Eye, EyeOff, Merge, MoreHorizontal, ScanFace, Share2 } from "lucide-react";
import { Avatar, Button, IconButton, InlineEdit, Menu, MenuItem, Skeleton } from "@lumilio/ui";
import { PageHeader, TablePage } from "@/components/page";
import { CollectionState } from "@/components/collection";
import { AssetBrowser, AssetBrowserScope } from "@/features/assets";
import { WorkerProvider } from "@/contexts/WorkerProvider";
import { useBreadcrumbs } from "@/components/breadcrumbs";
import { useMessage } from "@/features/notifications";
import {
  CreateShareLinkModal,
  createShareSelectedBulkAction,
  type ShareSourceKind,
} from "@/features/share";
import type { AssetsBulkActionContext, AssetsBulkActionItem } from "@/lib/assets/bulkActions";
import { assetUrls } from "@/lib/assets/assetUrls";
import { localizeAPIProblem, localizeProblem } from "@/lib/http-commons/problem";
import { useI18n } from "@/lib/i18n.tsx";
import { usePersonDetails, useSetPersonHidden } from "../../api/usePeople";
import PersonFacesDialog from "./PersonFacesDialog";
import PersonMergeDialog from "./PersonMergeDialog";

const PersonAssetsContent = () => {
  const { t } = useI18n();
  const showMessage = useMessage();
  const { personId } = useParams<{ personId: string }>();
  const [dialog, setDialog] = useState<"faces" | "merge" | null>(null);
  const [shareRequest, setShareRequest] = useState<{
    sourceKind: ShareSourceKind;
    assetIds?: string[];
    sourceRef?: string;
  } | null>(null);
  const personIdNumber = personId ? Number(personId) : 0;

  const { person, isError, error, refetch, renamePerson } = usePersonDetails(
    personIdNumber || undefined,
  );
  const { setPersonHidden, isUpdatingHidden } = useSetPersonHidden();

  const rename = useCallback(
    async (next: string) => {
      try {
        await renamePerson(next.trim());
      } catch (failure) {
        throw new Error(
          localizeAPIProblem(
            failure,
            t,
            t("people.details.renameError", "The name could not be saved."),
          ),
        );
      }
    },
    [renamePerson, t],
  );

  const toggleHidden = async () => {
    if (!personIdNumber || !person) return;
    const next = !person.is_hidden;
    try {
      await setPersonHidden(personIdNumber, next);
      showMessage(
        "success",
        next
          ? t("people.hidden.hiddenToast", "Person hidden")
          : t("people.hidden.unhiddenToast", "Person restored"),
      );
    } catch (failure) {
      showMessage(
        "error",
        localizeAPIProblem(
          failure,
          t,
          t("people.hidden.error", "The person could not be updated."),
        ),
      );
    }
  };

  const bulkActions = useCallback(
    (_context: AssetsBulkActionContext): AssetsBulkActionItem[] => [
      createShareSelectedBulkAction(
        t("assets.assetsPageHeader.bulkActions.share.label", "Share"),
        (assetIds) => setShareRequest({ sourceKind: "asset_snapshot", assetIds }),
      ),
    ],
    [t],
  );

  const name = person?.name ?? "";
  const displayName = name || t("people.unnamed", "Unnamed");
  useBreadcrumbs([
    { label: t("collections.sections.people", "People"), to: "/collections/people" },
    { label: displayName },
  ]);

  const facts = person?.is_hidden
    ? t("people.details.hiddenSentence", "Hidden from the people list.")
    : person && !person.name
      ? t(
          "people.details.unconfirmedHint",
          "This person is still unnamed. Give them a name when you are confident.",
        )
      : undefined;

  const header = (
    <PageHeader
      leading={
        <Avatar
          size={64}
          name={name}
          src={
            person?.has_cover && person.person_id
              ? assetUrls.getPersonCoverUrl(person.person_id)
              : null
          }
        />
      }
      title={
        person ? (
          <div className="w-72 max-w-full">
            <InlineEdit
              className="-ml-2 [&_button]:text-page [&_input]:text-page"
              value={name}
              placeholder={t("people.details.renamePlaceholder", "Name this person")}
              aria-label={t("people.details.nameLabel", "Name")}
              onCommit={rename}
              validate={(next) =>
                next.trim() ? null : t("people.details.nameRequired", "A person needs a name.")
              }
            />
          </div>
        ) : (
          <Skeleton className="h-6 w-40" />
        )
      }
      count={person?.asset_count}
      facts={facts}
      actions={
        <>
          <Button
            variant="ghost"
            leadingIcon={<ScanFace />}
            disabled={!person}
            onClick={() => setDialog("faces")}
          >
            {t("people.details.reviewFaces", "Review faces")}
          </Button>
          <Menu
            align="end"
            trigger={
              <IconButton
                label={t("common.moreActions", "More actions")}
                icon={<MoreHorizontal />}
                disabled={!person}
              />
            }
          >
            <MenuItem
              icon={<Share2 />}
              disabled={!personIdNumber}
              onSelect={() =>
                setShareRequest({ sourceKind: "person", sourceRef: String(personIdNumber) })
              }
            >
              {t("people.details.shareAction", "Share")}
            </MenuItem>
            <MenuItem icon={<Merge />} onSelect={() => setDialog("merge")}>
              {t("people.details.mergeAction", "Merge people")}
            </MenuItem>
            <MenuItem
              icon={person?.is_hidden ? <Eye /> : <EyeOff />}
              disabled={isUpdatingHidden}
              onSelect={() => void toggleHidden()}
            >
              {person?.is_hidden
                ? t("people.details.showAction", "Show in the people list")
                : t("people.details.hideAction", "Hide from the people list")}
            </MenuItem>
          </Menu>
        </>
      }
    />
  );

  return (
    <TablePage header={header} scroll="content">
      <CollectionState
        status={isError ? "error" : "ready"}
        empty={null}
        error={{
          message: localizeProblem(
            error,
            t,
            t("people.details.loadError", "This person could not be loaded."),
          ),
          onRetry: () => void refetch(),
        }}
      >
        <AssetBrowser
          title={displayName}
          viewKey={`person:${personId}`}
          constraint={{ person_id: personIdNumber }}
          embedded
          bulkActions={bulkActions}
        />
      </CollectionState>
      <PersonFacesDialog
        open={dialog === "faces"}
        personId={personIdNumber}
        onClose={() => setDialog(null)}
      />
      <PersonMergeDialog
        open={dialog === "merge"}
        personId={personIdNumber}
        name={displayName}
        onClose={() => setDialog(null)}
      />
      <CreateShareLinkModal
        open={shareRequest !== null}
        onClose={() => setShareRequest(null)}
        sourceKind={shareRequest?.sourceKind ?? "asset_snapshot"}
        assetIds={shareRequest?.assetIds}
        sourceRef={shareRequest?.sourceRef}
        defaultTitle={shareRequest?.sourceKind === "person" ? displayName : undefined}
      />
    </TablePage>
  );
};

const PersonDetails = () => {
  const { personId } = useParams<{ personId: string }>();

  return (
    <WorkerProvider>
      <AssetBrowserScope
        key={`person:${personId}`}
        scopeId={`person:${personId}`}
        basePath={`/people/${personId}`}
      >
        <PersonAssetsContent />
      </AssetBrowserScope>
    </WorkerProvider>
  );
};

export default PersonDetails;
