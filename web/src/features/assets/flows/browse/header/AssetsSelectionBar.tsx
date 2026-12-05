import {
  Download,
  FolderPlus,
  Heart,
  Layers2,
  MoreHorizontal,
  Star,
  Tags,
  Trash2,
} from "lucide-react";
import type { ReactNode } from "react";
import { Button, ConfirmDialog, Dialog, Menu, MenuItem, MenuSeparator, MenuSub } from "@lumilio/ui";
import { SelectionBar } from "@/components/page";
import { Group, Row } from "@/components/ledger";
import { useI18n } from "@/lib/i18n";
import type { AssetsBulkActionItem } from "@/lib/assets/bulkActions";
import TagPickerMenu from "../../../components/TagPickerMenu";
import type { SelectionActionOptions } from "./types";
import { useSelectionActions, type SelectionActions } from "./useSelectionActions";

/** One bulk action as the bar draws it. */
interface BarAction {
  id: string;
  label: string;
  icon?: ReactNode;
  onSelect: () => void;
  disabled?: boolean;
  danger?: boolean;
  primary?: boolean;
}

/** Up to this many actions are visible buttons; more go into one Menu. */
const VISIBLE_ACTION_LIMIT = 3;

function customAction(action: AssetsBulkActionItem, bulk: SelectionActions): BarAction {
  return {
    id: action.id,
    label: action.label,
    icon: action.icon,
    onSelect: () => bulk.handleCustomBulkActionClick(action),
    disabled: action.disabled || bulk.isRunningCustomAction,
    danger: action.tone === "danger",
  };
}

/**
 * Replaces the page header while assets are selected: close, the count, and
 * the bulk actions. Reversible actions run at once (Move to Trash answers with
 * an Undo toast); an irreversible one asks first in a dialog that names it.
 */
export function AssetsSelectionBar(props: SelectionActionOptions) {
  const { t } = useI18n();
  const bulk = useSelectionActions(props);
  const { selection, isDefaultActionHidden } = bulk;
  const noSelection = selection.selectedCount === 0;

  const customActions = bulk.visibleCustomBulkActions.map((action) => customAction(action, bulk));
  const defaultsOnlyCustom = [
    "set-rating",
    "set-liked",
    "stack-selected",
    "add-tags",
    "add-to-album",
    "download",
    "delete-assets",
  ].every((id) => isDefaultActionHidden(id));

  // Few actions (a Trash, a picker) are visible buttons; the library's many go into one Menu.
  const flatCount =
    customActions.length +
    [
      "set-rating",
      "set-liked",
      "stack-selected",
      "add-tags",
      "add-to-album",
      "download",
      "delete-assets",
    ].filter((id) => !isDefaultActionHidden(id)).length;
  const asButtons = defaultsOnlyCustom && flatCount <= VISIBLE_ACTION_LIMIT;

  const ratingOptions = [5, 4, 3, 2, 1, 0];

  const actions = asButtons ? (
    <>
      {customActions.map((action, index) => (
        <Button
          key={action.id}
          size="sm"
          variant={index === 0 && customActions.length > 1 ? "ink" : "outline"}
          disabled={action.disabled || noSelection}
          pending={bulk.isRunningCustomAction && !action.disabled}
          leadingIcon={action.icon}
          onClick={action.onSelect}
        >
          {action.label}
        </Button>
      ))}
    </>
  ) : bulk.hasBulkActionItems ? (
    <Menu
      align="end"
      trigger={
        <Button size="sm" disabled={noSelection} trailingIcon={<MoreHorizontal />}>
          {t("assets.assetsPageHeader.actions.title", "Actions")}
        </Button>
      }
    >
      {!isDefaultActionHidden("set-rating") ? (
        <MenuSub
          label={t("assets.assetsPageHeader.actions.setRating", { defaultValue: "Set Rating" })}
          icon={<Star />}
        >
          {ratingOptions.map((rating) => (
            <MenuItem key={rating} onSelect={() => void bulk.handleSetRating(rating)}>
              {rating === 0
                ? t("assets.assetsPageHeader.actions.unrated", { defaultValue: "Unrated" })
                : t("assets.filterTool.ratingSection.rating_n", { n: rating })}
            </MenuItem>
          ))}
        </MenuSub>
      ) : null}
      {!isDefaultActionHidden("set-liked") ? (
        <MenuSub
          label={t("assets.assetsPageHeader.actions.likedMenu", { defaultValue: "Liked" })}
          icon={<Heart />}
        >
          <MenuItem onSelect={() => void bulk.handleSetLiked(true)}>
            {t("assets.assetsPageHeader.actions.like", { defaultValue: "Liked" })}
          </MenuItem>
          <MenuItem onSelect={() => void bulk.handleSetLiked(false)}>
            {t("assets.assetsPageHeader.actions.unlike", { defaultValue: "Unliked" })}
          </MenuItem>
        </MenuSub>
      ) : null}
      {!isDefaultActionHidden("stack-selected") ? (
        <MenuItem
          icon={<Layers2 />}
          disabled={bulk.stackSelectedBulkAction.disabled || bulk.isRunningCustomAction}
          onSelect={() => bulk.handleCustomBulkActionClick(bulk.stackSelectedBulkAction)}
        >
          {bulk.stackSelectedBulkAction.label}
        </MenuItem>
      ) : null}
      {customActions.map((action) => (
        <MenuItem
          key={action.id}
          icon={action.icon}
          danger={action.danger}
          disabled={action.disabled}
          onSelect={action.onSelect}
        >
          {action.label}
        </MenuItem>
      ))}
      <MenuSeparator />
      {!isDefaultActionHidden("add-tags") ? (
        <MenuItem icon={<Tags />} onSelect={bulk.handleAddTagsClick}>
          {t("assets.assetsPageHeader.actions.addTags", { defaultValue: "Add tags" })}
        </MenuItem>
      ) : null}
      {!isDefaultActionHidden("add-to-album") ? (
        <MenuItem icon={<FolderPlus />} onSelect={bulk.handleAddToAlbumClick}>
          {t("assets.assetsPageHeader.actions.addToAlbum", "Add to Album")}
        </MenuItem>
      ) : null}
      {!isDefaultActionHidden("download") ? (
        <MenuItem icon={<Download />} onSelect={() => void bulk.handleDownloadAll()}>
          {t("assets.assetsPageHeader.actions.downloadAll", "Download All")}
        </MenuItem>
      ) : null}
      {!isDefaultActionHidden("delete-assets") ? (
        <>
          <MenuSeparator />
          <MenuItem danger icon={<Trash2 />} onSelect={() => void bulk.handleTrashSelected()}>
            {t("assets.assetsPageHeader.actions.deleteSelected", "Move to Trash")}
          </MenuItem>
        </>
      ) : null}
    </Menu>
  ) : null;

  return (
    <>
      <SelectionBar
        count={selection.selectedCount}
        onClose={() => selection.setEnabled(false)}
        actions={actions}
      />
      <SelectionDialogs bulk={bulk} />
    </>
  );
}

function SelectionDialogs({ bulk }: { bulk: SelectionActions }) {
  const { t } = useI18n();
  const action = bulk.confirmableCustomAction;
  const description = action?.confirmationMessage ?? bulk.renderAffectedAssetHint();
  const title = action?.confirmationTitle ?? action?.label;

  return (
    <>
      {action && action.tone === "danger" ? (
        <ConfirmDialog
          open
          onOpenChange={(open) => {
            if (!open) bulk.setConfirmableCustomAction(null);
          }}
          title={title}
          description={description}
          confirmLabel={action.label}
          tone="danger"
          pending={bulk.isRunningCustomAction}
          onConfirm={() => void bulk.executeCustomBulkAction(action)}
        />
      ) : action ? (
        <Dialog
          open
          onOpenChange={(open) => {
            if (!open) bulk.setConfirmableCustomAction(null);
          }}
          size="sm"
          title={title}
          description={description}
          dismissible={!bulk.isRunningCustomAction}
          primaryAction={{
            label: t("common.confirm", { defaultValue: "Confirm" }),
            variant: "ink",
            pending: bulk.isRunningCustomAction,
            onClick: () => void bulk.executeCustomBulkAction(action),
          }}
        />
      ) : null}

      <Dialog
        open={bulk.isAlbumModalOpen}
        onOpenChange={bulk.setIsAlbumModalOpen}
        size="md"
        title={t("assets.assetsPageHeader.addToAlbumModal.title")}
        description={t("assets.assetsPageHeader.addToAlbumModal.message", {
          count: bulk.selectedItemCount,
        })}
        dismissible={!bulk.isAddingToAlbum}
      >
        {bulk.isLoadingAlbums ? (
          <p className="text-body text-fg-muted">{t("common.loading", "Loading")}</p>
        ) : bulk.albums.length > 0 ? (
          <Group className="max-h-80 overflow-y-auto">
            {bulk.albums.map((album) => (
              <Row
                key={album.album_id}
                name={album.album_name}
                description={t("assets.assetsPageHeader.addToAlbumModal.itemCount", {
                  count: album.asset_count || 0,
                })}
                action={
                  <Button
                    size="sm"
                    pending={bulk.isAddingToAlbum}
                    onClick={() => void bulk.handleSelectAlbum(album.album_id!)}
                  >
                    {t("assets.assetsPageHeader.addToAlbumModal.add", "Add")}
                  </Button>
                }
              />
            ))}
          </Group>
        ) : (
          <p className="text-body text-fg-muted">
            {t("assets.assetsPageHeader.addToAlbumModal.noAlbumsFound")}
          </p>
        )}
      </Dialog>

      <Dialog
        open={bulk.isTagsModalOpen}
        onOpenChange={(open) => {
          if (!open) bulk.closeTagsModal();
        }}
        size="sm"
        title={t("assets.assetsPageHeader.addTagsModal.title", { defaultValue: "Add tags" })}
        description={t("assets.assetsPageHeader.addTagsModal.message", {
          count: bulk.selectedItemCount,
          defaultValue: "Add tags to {{count}} selected items.",
        })}
        dismissible={!bulk.isAddingTags}
        primaryAction={{
          label: t("assets.assetsPageHeader.addTagsModal.apply", {
            count: bulk.pendingTags.length,
            defaultValue: "Apply {{count}} tags",
          }),
          variant: "ink",
          disabled: bulk.pendingTags.length === 0,
          pending: bulk.isAddingTags,
          onClick: () => void bulk.handleApplyTags(),
        }}
      >
        <TagPickerMenu
          query={bulk.tagQuery}
          onQueryChange={bulk.setTagQuery}
          checked={bulk.pendingTags}
          suggestions={bulk.tagSuggestionItems}
          onToggleChecked={bulk.removePendingTag}
          onSelectSuggestion={bulk.addPendingTag}
          showCreate={bulk.showCreateTag}
          createLabel={t("assets.assetsPageHeader.addTagsModal.create", {
            name: bulk.trimmedTagQuery,
            defaultValue: 'Create "{{name}}"',
          })}
          onCreate={bulk.handleCreatePendingTag}
          loading={bulk.tagSuggestionsQuery.isFetching}
          placeholder={t("assets.assetsPageHeader.addTagsModal.searchPlaceholder", {
            defaultValue: "Search or create tags…",
          })}
          loadingText={t("assets.assetsPageHeader.addTagsModal.loading", {
            defaultValue: "Loading tags…",
          })}
          noResultsText={t("assets.assetsPageHeader.addTagsModal.noResults", {
            defaultValue: "No matching tags",
          })}
          autoFocus
          onKeyDown={(event) => {
            if (event.key === "Enter") {
              event.preventDefault();
              if (bulk.showCreateTag) bulk.handleCreatePendingTag();
              else if (bulk.tagSuggestionItems[0]) bulk.addPendingTag(bulk.tagSuggestionItems[0]);
            }
          }}
        />
      </Dialog>
    </>
  );
}
