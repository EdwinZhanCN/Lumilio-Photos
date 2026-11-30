import { Check } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { Dialog } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n";
import { AssetBrowserScope } from "../flows/browse/selection/AssetBrowserScope";
import SquareGallery from "../flows/browse/gallery/SquareGallery/SquareGallery";
import PhotosLoadingSkeleton from "../flows/browse/gallery/LoadingSkeleton";
import { BrowseHeaderControls } from "../flows/browse/header/BrowseHeaderControls";
import { AssetsSelectionBar } from "../flows/browse/header/AssetsSelectionBar";
import { useAssetBrowser } from "../flows/browse/useAssetBrowser";
import {
  useAssetSelection,
  useAssetSelectionActions,
} from "../flows/browse/selection/useAssetSelection";
import { resolveBrowseSelectedAssetIds } from "../model/browseItems";
import type { AssetsBulkActionInput } from "@/lib/assets/bulkActions";
import {
  pickAssetUserFilter,
  stripConstrainedAssetUserFilter,
  type AssetUserFilter,
  type AssetUserFilterKey,
} from "../model/filter";
import type { SortByType } from "../types";

const DEFAULT_LOCKED_FIELDS: readonly AssetUserFilterKey[] = ["type"];

type PhotoPickerContentProps = {
  onSelect?: (id: string) => void;
  onConfirm?: (ids: string[]) => Promise<void> | void;
  selectionMode: "single" | "multiple";
  confirmLabel?: string;
  isConfirming?: boolean;
  title?: string;
  hideHeading?: boolean;
  initialFilters: AssetUserFilter;
  lockedFields: readonly AssetUserFilterKey[];
};

export type PhotoPickerProps = {
  scopeId: string;
  onSelect?: (id: string) => void;
  onConfirm?: (ids: string[]) => Promise<void> | void;
  selectionMode?: "single" | "multiple";
  confirmLabel?: string;
  isConfirming?: boolean;
  /** Defaults to photos; pass null when the workflow accepts photos and videos. */
  typeFilter?: "PHOTO" | "VIDEO" | null;
  title?: string;
  /** The heading is drawn only for screen readers (a dialog already shows its title). */
  hideHeading?: boolean;
  initialFilters?: AssetUserFilter;
  lockedFields?: readonly AssetUserFilterKey[];
};

function PhotoPickerContent({
  onSelect,
  onConfirm,
  selectionMode,
  confirmLabel,
  isConfirming = false,
  title,
  hideHeading = false,
  initialFilters,
  lockedFields,
}: PhotoPickerContentProps): React.JSX.Element {
  const { t } = useI18n();
  const constraint = useMemo(
    () => pickAssetUserFilter(initialFilters, lockedFields),
    [initialFilters, lockedFields],
  );
  const [sortBy, setSortBy] = useState<SortByType>("date_captured");
  const [userFilter, setUserFilter] = useState<AssetUserFilter>(() =>
    stripConstrainedAssetUserFilter(initialFilters, constraint),
  );
  const { clear: clearSelection, setEnabled: setSelectionEnabled } = useAssetSelectionActions();
  const selection = useAssetSelection();

  const { browseGroups, browseItems, isLoading, isLoadingMore, fetchMore, hasMore } =
    useAssetBrowser({
      withGroups: true,
      sortBy,
      constraint,
      userFilter,
    });

  useEffect(() => {
    clearSelection();
    setUserFilter(stripConstrainedAssetUserFilter(initialFilters, constraint));
    setSelectionEnabled(true);
  }, [clearSelection, constraint, initialFilters, setSelectionEnabled]);

  useEffect(() => {
    if (selectionMode === "single" && selection.enabled && selection.selectedCount > 0) {
      const id = resolveBrowseSelectedAssetIds(selection.selectedIds, browseItems)[0];
      if (id && onSelect) {
        onSelect(id);
      }
    }
  }, [
    browseItems,
    onSelect,
    selection.enabled,
    selection.selectedCount,
    selection.selectedIds,
    selectionMode,
  ]);

  const pickerBulkActions = useMemo<AssetsBulkActionInput | undefined>(() => {
    if (selectionMode !== "multiple" || !onConfirm) return undefined;
    return (context) => [
      {
        id: "confirm-photo-picker",
        label: confirmLabel ?? t("assets.photoPicker.confirm", "Add selected assets"),
        icon: <Check className="size-4" />,
        disabled: context.selectedAssetIds.length === 0 || isConfirming,
        onRun: async () => {
          await onConfirm(context.selectedAssetIds);
          context.clearSelection();
        },
      },
    ];
  }, [confirmLabel, isConfirming, onConfirm, selectionMode, t]);

  const heading =
    title ??
    t("collections.createModal.coverPicker.title", {
      defaultValue: "Pick a photo",
    });

  return (
    <div className="flex h-full min-h-0 flex-col overflow-hidden">
      <div className="flex shrink-0 flex-wrap items-center gap-1.5 px-4 py-3">
        <h2 className={hideHeading ? "sr-only" : "min-w-0 flex-1 truncate text-body font-medium"}>
          {heading}
        </h2>
        {hideHeading ? <span className="flex-1" /> : null}
        <BrowseHeaderControls
          sortBy={sortBy}
          onSortByChange={setSortBy}
          filter={userFilter}
          constraint={constraint}
          onFiltersChange={setUserFilter}
          selectHidden
        />
      </div>
      {pickerBulkActions ? (
        <div className="shrink-0 px-4 pb-3">
          <AssetsSelectionBar
            browseItems={browseItems}
            bulkActions={pickerBulkActions}
            hiddenBulkActions={HIDDEN_PICKER_ACTIONS}
          />
        </div>
      ) : null}
      <div className="min-h-0 flex-1 overflow-x-hidden overflow-y-auto overscroll-contain px-4">
        {isLoading && browseItems.length === 0 ? (
          <PhotosLoadingSkeleton />
        ) : (
          <SquareGallery
            browseGroups={browseGroups}
            openCarousel={() => {}}
            onLoadMore={fetchMore}
            hasMore={hasMore}
            isLoadingMore={isLoadingMore}
            isLoading={isLoading && browseItems.length === 0}
            columns={5}
            emptyStateTitle={t("assets.all.emptyTitle")}
            emptyStateDescription={t("assets.all.emptyDescription")}
          />
        )}
      </div>
    </div>
  );
}

const HIDDEN_PICKER_ACTIONS = [
  "set-rating",
  "set-liked",
  "stack-selected",
  "add-tags",
  "add-to-album",
  "download",
  "delete-assets",
] as const;

export default function PhotoPicker({
  scopeId,
  onSelect,
  onConfirm,
  selectionMode = "single",
  confirmLabel,
  isConfirming = false,
  typeFilter = "PHOTO",
  title,
  hideHeading,
  initialFilters,
  lockedFields = DEFAULT_LOCKED_FIELDS,
}: PhotoPickerProps): React.JSX.Element {
  const pickerInitialFilters = useMemo<AssetUserFilter>(
    () => ({
      ...initialFilters,
      type: typeFilter ?? undefined,
    }),
    [initialFilters, typeFilter],
  );
  const pickerLockedFields = useMemo<readonly AssetUserFilterKey[]>(
    () =>
      typeFilter
        ? Array.from(new Set<AssetUserFilterKey>(["type", ...lockedFields]))
        : lockedFields.filter((field) => field !== "type"),
    [lockedFields, typeFilter],
  );

  return (
    <AssetBrowserScope
      scopeId={scopeId}
      defaultSelectionMode={selectionMode}
      initialSelection={{ selectionMode }}
    >
      <PhotoPickerContent
        onSelect={onSelect}
        onConfirm={onConfirm}
        selectionMode={selectionMode}
        confirmLabel={confirmLabel}
        isConfirming={isConfirming}
        title={title}
        hideHeading={hideHeading}
        initialFilters={pickerInitialFilters}
        lockedFields={pickerLockedFields}
      />
    </AssetBrowserScope>
  );
}

type PhotoPickerDialogProps = Omit<PhotoPickerProps, "title"> & {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** The dialog's title. */
  title: string;
};

/** The picker in a `Dialog`: a large dialog around the same wall, one asset to choose. */
export function PhotoPickerDialog({
  open,
  onOpenChange,
  title,
  ...pickerProps
}: PhotoPickerDialogProps) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange} title={title} size="lg" hideCancel>
      <div className="h-[60dvh] min-h-0 overflow-hidden rounded-lg border border-border">
        <PhotoPicker {...pickerProps} title={title} hideHeading />
      </div>
    </Dialog>
  );
}
