import { ListFilter } from "lucide-react";
import { useCallback, useEffect, useMemo, useReducer, useRef, useState } from "react";
import { Button, IconButton, Popover } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n";
import { countActiveAssetUserFilters, type AssetUserFilterKey } from "../../../model/filter";
import {
  buildAssetUserFilter,
  buildLockedInitialFilter,
  createFilterDraft,
  createLockedFieldSet,
  filterDraftReducer,
} from "./filterState";
import {
  CompositionSection,
  LikeSection,
  RatingSection,
  StackSection,
  TypeSection,
} from "./sections/ChoiceSections";
import { LocationSection } from "./sections/LocationSection";
import { CameraMakeSection, LensSection, TagSection } from "./sections/MetadataSections";
import { DateSection, FilenameSection } from "./sections/ValueSections";
import type { FilterDraft, FilterToolProps } from "./types";
import { useFilterOptions } from "./useFilterOptions";

export type { FilenameOperator, MediaTypeFilter } from "./types";

export default function FilterTool({
  initial,
  onChange,
  autoApply = true,
  lockedFields,
  cameraModelOptions,
  lensOptions,
  fetchCameraModels,
  fetchLenses,
  compact = false,
}: FilterToolProps) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  // The location section opens a dialog from inside the panel; clicking it must not close the panel.
  const nestedDialogOpenRef = useRef(false);
  const initialFilter = useMemo(() => initial ?? {}, [initial]);
  const initialHash = useMemo(() => JSON.stringify(initialFilter), [initialFilter]);
  const lastSyncedInitialHashRef = useRef(initialHash);
  const lastAutoAppliedHashRef = useRef("");

  const lockedFieldSet = useMemo(() => createLockedFieldSet(lockedFields), [lockedFields]);
  const lockedFieldsHash = useMemo(
    () => Array.from(lockedFieldSet).sort().join("|"),
    [lockedFieldSet],
  );
  const isFieldLocked = useCallback(
    (field: AssetUserFilterKey) => lockedFieldSet.has(field),
    [lockedFieldSet],
  );
  const [filterDraft, dispatchFilterDraft] = useReducer(
    filterDraftReducer,
    createFilterDraft(initialFilter),
  );
  const setDraftField = useCallback(
    <Key extends keyof FilterDraft>(key: Key, value: FilterDraft[Key]) => {
      dispatchFilterDraft({ type: "set", key, value });
    },
    [],
  );

  useEffect(() => {
    if (lastSyncedInitialHashRef.current === initialHash) return;
    lastSyncedInitialHashRef.current = initialHash;

    dispatchFilterDraft({
      type: "replace",
      draft: createFilterDraft(initialFilter),
    });
  }, [initialFilter, initialHash]);

  const { cameraModelItems, lensItems, loadingOptions } = useFilterOptions({
    open,
    cameraModelOptions,
    lensOptions,
    fetchCameraModels,
    fetchLenses,
  });

  const appliedFilter = useMemo(
    () => buildAssetUserFilter(filterDraft, initialFilter, lockedFieldSet),
    [filterDraft, initialFilter, initialHash, lockedFieldSet, lockedFieldsHash],
  );
  // PHOTO and VIDEO live in the header's 3-way type switch, so only AUDIO counts in Filter.
  const enabledCount = useMemo(
    () =>
      countActiveAssetUserFilters(
        appliedFilter.type === "AUDIO" ? appliedFilter : { ...appliedFilter, type: undefined },
      ),
    [appliedFilter],
  );

  const onChangeRef = useRef(onChange);
  onChangeRef.current = onChange;

  useEffect(() => {
    if (!autoApply) return;
    const nextHash = JSON.stringify(appliedFilter);
    if (lastAutoAppliedHashRef.current === nextHash) return;
    lastAutoAppliedHashRef.current = nextHash;
    onChangeRef.current?.(appliedFilter);
  }, [appliedFilter, autoApply]);

  const resetAll = useCallback(() => {
    const lockedFilter = buildLockedInitialFilter(initialFilter, lockedFieldSet);
    dispatchFilterDraft({
      type: "replace",
      draft: createFilterDraft(lockedFilter),
    });
    if (!autoApply) onChange?.(lockedFilter);
  }, [autoApply, initialFilter, initialHash, lockedFieldSet, lockedFieldsHash, onChange]);

  const applyNow = useCallback(() => {
    onChangeRef.current?.(appliedFilter);
    setOpen(false);
  }, [appliedFilter]);

  const stackSelection = useMemo(
    () => ({ membership: filterDraft.stackMembership, kinds: filterDraft.stackKinds }),
    [filterDraft.stackMembership, filterDraft.stackKinds],
  );

  const typeLocked = isFieldLocked("type");
  const compositionLocked = isFieldLocked("media_item");
  const stackLocked = isFieldLocked("stack");
  const ratingLocked = isFieldLocked("rating");
  const likedLocked = isFieldLocked("liked");
  const filenameLocked = isFieldLocked("filename");
  const dateLocked = isFieldLocked("date");
  const locationLocked = isFieldLocked("location");
  const cameraModelLocked = isFieldLocked("camera_model");
  const lensLocked = isFieldLocked("lens");
  const tagLocked = isFieldLocked("tag_names");

  const trigger = compact ? (
    <IconButton
      size="md"
      tooltip={false}
      icon={<ListFilter />}
      pressed={enabledCount > 0}
      label={
        enabledCount > 0
          ? `${t("assets.filterTool.main.filters_button_title")} (${enabledCount})`
          : t("assets.filterTool.main.filters_button_title")
      }
    />
  ) : (
    <Button
      variant="ghost"
      size="sm"
      leadingIcon={<ListFilter />}
      aria-label={t("assets.filterTool.main.filters_button_title")}
    >
      {t("assets.filterTool.main.filters_header")}
      {enabledCount > 0 ? <span className="text-fg-muted tabular-nums">{enabledCount}</span> : null}
    </Button>
  );

  return (
    <Popover
      trigger={trigger}
      align="end"
      open={open}
      onOpenChange={(next) => {
        if (!next && nestedDialogOpenRef.current) return;
        setOpen(next);
      }}
      title={t("assets.filterTool.main.filters_header")}
    >
      <div className="flex w-80 max-w-full flex-col gap-4">
        {enabledCount > 0 ? (
          <p className="text-caption text-fg-muted">
            {t("assets.filterTool.main.active_filters_count", { count: enabledCount })}
          </p>
        ) : null}
        <TypeSection
          locked={typeLocked}
          value={filterDraft.type}
          onValueChange={(value) => setDraftField("type", value)}
        />
        <LikeSection
          locked={likedLocked}
          value={filterDraft.liked}
          onValueChange={(value) => setDraftField("liked", value)}
        />
        <RatingSection
          locked={ratingLocked}
          value={filterDraft.rating}
          onValueChange={(value) => setDraftField("rating", value)}
        />
        <CompositionSection
          locked={compositionLocked}
          value={filterDraft.composition}
          onValueChange={(value) => setDraftField("composition", value)}
        />
        <StackSection
          locked={stackLocked}
          value={stackSelection}
          onValueChange={(value) => {
            setDraftField("stackMembership", value.membership);
            setDraftField("stackKinds", value.kinds);
          }}
        />
        <FilenameSection
          locked={filenameLocked}
          operator={filterDraft.filenameOperator}
          onOperatorChange={(value) => setDraftField("filenameOperator", value)}
          value={filterDraft.filenameValue}
          onValueChange={(value) => setDraftField("filenameValue", value)}
        />
        <DateSection
          locked={dateLocked}
          from={filterDraft.dateFrom}
          onFromChange={(value) => setDraftField("dateFrom", value)}
          to={filterDraft.dateTo}
          onToChange={(value) => setDraftField("dateTo", value)}
        />
        <LocationSection
          locked={locationLocked}
          value={filterDraft.location}
          onValueChange={(value) => setDraftField("location", value)}
          onDialogOpenChange={(isOpen) => {
            nestedDialogOpenRef.current = isOpen;
          }}
        />
        <CameraMakeSection
          locked={cameraModelLocked}
          value={filterDraft.cameraModel}
          onValueChange={(value) => setDraftField("cameraModel", value)}
          items={cameraModelItems}
          loading={loadingOptions}
        />
        <LensSection
          locked={lensLocked}
          value={filterDraft.lens}
          onValueChange={(value) => setDraftField("lens", value)}
          items={lensItems}
          loading={loadingOptions}
        />
        <TagSection
          locked={tagLocked}
          value={filterDraft.tagNames}
          onValueChange={(value) => setDraftField("tagNames", value)}
        />
        <div className="sticky -bottom-3 -mx-3 -mb-3 flex items-center justify-between border-t border-border bg-bg-raised px-3 py-2">
          <Button variant="ghost" size="sm" onClick={resetAll} disabled={enabledCount === 0}>
            {t("assets.filterTool.main.reset_button")}
          </Button>
          {!autoApply ? (
            <Button variant="ink" size="sm" onClick={applyNow}>
              {t("assets.filterTool.main.apply_button")}
            </Button>
          ) : null}
        </div>
      </div>
    </Popover>
  );
}
