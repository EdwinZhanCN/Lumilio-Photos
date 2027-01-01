// The filter popover (web/'s FilterTool on nsh): an unapplied draft over
// web/'s filterState reducer, committed by Apply. A section is active because
// it holds a value; "All" clears a choice. Locked fields (a view's
// constraint) show their value and cannot change.
// The tag section is web/'s TagPickerMenu (query, chosen, matches).
// The location section is web/'s LocationSection: the box's four edges, and
// Pick on map (a centre and a radius in km, Generate BBox: centerToBBox).
// Dates take YYYY-MM-DD as web/'s date inputs send.
import { currentPosition, locationAvailability, offersLocation } from "../../../platform/location";
import { computed, resource, Scroll, signal, Text, View } from "nsh";
import type { JSX } from "nsh/jsx-runtime";
import { t } from "nsh/i18n";
import { Button, Field, type IconName } from "lumilio-ui";
import { SegmentedControl, Select } from "lumilio-ui/controls";
import { TagPicker } from "./TagPicker";
import { Popover } from "lumilio-ui/overlays";
import { tn } from "../../../lib/i18n";
import { api } from "../../../lib/session";
import { countActiveAssetUserFilters, type AssetUserFilter, type AssetUserFilterKey, type StackKind, type StackMembership } from "../model/filter";
import { buildAssetUserFilter, buildLockedInitialFilter, centerToBBox, createFilterDraft, createLockedFieldSet, filterDraftReducer, isZeroBBox } from "./filterState";
import type { FilterDraft } from "./types";

const ALL = "all";

function Section(props: { title: string; locked?: boolean; active?: boolean; onClear?: () => void; children: JSX.Element }) {
  return (
    <View role="group" accessibilityLabel={props.title} class="min-w-0 gap-1.5">
      <View class="min-h-7 flex-row items-center justify-between">
        <View class="flex-row items-center gap-1">
          <Text class="text-sm font-medium text-fg">{props.title}</Text>
          {props.locked ? <Text class="text-xs text-fg-subtle">{t("assets.filterTool.sectionShell.locked")}</Text> : null}
        </View>
        {props.onClear && props.active && !props.locked ? <Button variant="ghost" size="sm" label={t("assets.filterTool.sectionShell.clear")} onPress={props.onClear} /> : null}
      </View>
      {props.children}
    </View>
  );
}

/** A choice with "All": one line, never wraps (web/'s ChoiceSelect). */
function Choice(props: { label: string; value: string | undefined; options: { value: string; title: string }[]; locked?: boolean; onChange: (value: string | undefined) => void }) {
  return (
    <Select
      size="sm"
      label={props.label}
      disabled={props.locked}
      value={props.value ?? ALL}
      options={[{ value: ALL, title: t("assets.filterTool.common.all") }, ...props.options]}
      onChange={(next) => props.onChange(!next || next === ALL ? undefined : next)}
    />
  );
}

type StackChoice = "unstacked" | "stacked" | "burst" | "manual";
const STACK_SELECTIONS: Record<StackChoice, { membership?: StackMembership; kinds: StackKind[] }> = {
  unstacked: { membership: "unstacked", kinds: [] },
  stacked: { membership: "stacked", kinds: [] },
  burst: { kinds: ["burst"] },
  manual: { kinds: ["manual"] },
};
/** Picking a single kind already implies "stacked", so both kinds read as "all stacks". */
function toStackChoice(draft: FilterDraft): StackChoice | undefined {
  if (draft.stackMembership === "unstacked") return "unstacked";
  if (draft.stackKinds.length === 1) return draft.stackKinds[0];
  if (draft.stackMembership === "stacked" || draft.stackKinds.length > 1) return "stacked";
  return undefined;
}

export function FilterTool(props: { initial: AssetUserFilter; lockedFields?: readonly AssetUserFilterKey[]; onChange: (filter: AssetUserFilter) => void }) {
  const open = signal(false);
  const draft = signal<FilterDraft>(createFilterDraft(props.initial));
  const locked = computed(() => createLockedFieldSet(props.lockedFields));
  const isLocked = (key: AssetUserFilterKey) => locked().has(key);
  const picking = signal(false);
  const availability = resource(locationAvailability);
  const locating = signal(false);
  const locationFailed = signal(false);
  async function locate() {
    if (locating() || availability() !== "available") return;
    locating.set(true);
    locationFailed.set(false);
    try {
      const position = await currentPosition();
      center.set({ ...center(), lat: String(position.lat), lon: String(position.lon) });
      picking.set(true);
    } catch {
      locationFailed.set(true);
    } finally {
      locating.set(false);
    }
  }
  const center = signal({ lat: "", lon: "", radius: "5" });
  const set = <Key extends keyof FilterDraft>(key: Key, value: FilterDraft[Key]) => draft.set(filterDraftReducer(draft(), { type: "set", key, value }));
  const applied = computed(() => buildAssetUserFilter(draft(), props.initial, locked()));
  // PHOTO and VIDEO live in the header's switch, so only AUDIO counts here.
  const enabledCount = computed(() => countActiveAssetUserFilters(applied().type === "AUDIO" ? applied() : { ...applied(), type: undefined }));
  const cameras = signal<string[]>([]);
  const lenses = signal<string[]>([]);
  let optionsLoaded = false;

  function onOpenChange(next: boolean) {
    if (next) {
      // The draft starts from what is applied each time the panel opens.
      draft.set(createFilterDraft(props.initial));
      if (!optionsLoaded) {
        optionsLoaded = true;
        void api.GET("/api/v1/assets/filter-options").then(({ data }) => {
          cameras.set(data?.camera_models ?? []);
          lenses.set(data?.lenses ?? []);
        });
      }
    }
    open.set(next);
  }
  const reset = () => {
    const lockedFilter = buildLockedInitialFilter(props.initial, locked());
    draft.set(createFilterDraft(lockedFilter));
    props.onChange(lockedFilter);
  };
  const apply = () => {
    props.onChange(applied());
    open.set(false);
  };
  const icon: IconName = "lucide/list-filter";

  return (
    <Popover
      align="end"
      title={t("assets.filterTool.main.filters_header")}
      open={open()}
      onOpenChange={onOpenChange}
      trigger={
        <Button
          variant="ghost"
          size="sm"
          leadingIcon={icon}
          pressed={enabledCount() > 0}
          label={enabledCount() > 0 ? `${t("assets.filterTool.main.filters_header")} ${enabledCount()}` : t("assets.filterTool.main.filters_header")}
          onPress={() => undefined}
        />
      }
    >
      <View testID="filter-tool" class="w-80 max-w-full gap-2">
        {/* The sections scroll under a fixed Reset and Apply: the popover
            outgrows a window, and the Location and Tags sections sit low. */}
        <Scroll style={{ maxHeight: 520 }}>
          <View class="gap-4 pb-2">
            {enabledCount() > 0 ? <Text class="text-xs text-fg-muted">{tn("assets.filterTool.main.active_filters_count", enabledCount())}</Text> : null}
            <Section title={t("assets.filterTool.typeSection.title")} locked={isLocked("type")}>
              <Choice
                label={t("assets.filterTool.typeSection.title")}
                locked={isLocked("type")}
                value={draft().type}
                options={[
                  { value: "PHOTO", title: t("assets.typeSwitch.photos") },
                  { value: "VIDEO", title: t("assets.typeSwitch.videos") },
                  { value: "AUDIO", title: t("assets.typeSwitch.audio") },
                ]}
                onChange={(value) => set("type", value as FilterDraft["type"])}
              />
            </Section>
            <Section title={t("assets.filterTool.likeSection.title")} locked={isLocked("liked")}>
              <SegmentedControl
                size="sm"
                label={t("assets.filterTool.likeSection.title")}
                value={draft().liked === undefined ? ALL : draft().liked ? "liked" : "unliked"}
                options={[
                  { value: ALL, title: t("assets.filterTool.common.all") },
                  { value: "liked", title: t("assets.filterTool.likeSection.liked") },
                  { value: "unliked", title: t("assets.filterTool.likeSection.unliked") },
                ]}
                onChange={(value) => !isLocked("liked") && set("liked", value === ALL ? undefined : value === "liked")}
              />
            </Section>
            <Section title={t("assets.filterTool.ratingSection.title")} locked={isLocked("rating")}>
              <Choice
                label={t("assets.filterTool.ratingSection.title")}
                locked={isLocked("rating")}
                value={draft().rating === undefined ? undefined : String(draft().rating)}
                options={[
                  ...[5, 4, 3, 2, 1].map((n) => ({ value: String(n), title: t("assets.filterTool.ratingSection.rating_n", { n }) })),
                  { value: "0", title: t("assets.filterTool.ratingSection.unrated_title") },
                ]}
                onChange={(value) => set("rating", value === undefined ? undefined : Number(value))}
              />
            </Section>
            <Section title={t("assets.filterTool.compositionSection.title")} locked={isLocked("media_item")}>
              <Choice
                label={t("assets.filterTool.compositionSection.title")}
                locked={isLocked("media_item")}
                value={draft().composition}
                options={[
                  { value: "contains_raw", title: t("assets.filterTool.compositionSection.contains_raw") },
                  { value: "jpeg_raw", title: t("assets.filterTool.compositionSection.jpeg_raw") },
                  { value: "raw_unpaired", title: t("assets.filterTool.compositionSection.raw_unpaired") },
                  { value: "no_raw", title: t("assets.filterTool.compositionSection.no_raw") },
                  { value: "live_photo", title: t("assets.filterTool.compositionSection.live_photo") },
                ]}
                onChange={(value) => set("composition", value as FilterDraft["composition"])}
              />
            </Section>
            <Section title={t("assets.filterTool.stackSection.title")} locked={isLocked("stack")}>
              <Choice
                label={t("assets.filterTool.stackSection.title")}
                locked={isLocked("stack")}
                value={toStackChoice(draft())}
                options={[
                  { value: "unstacked", title: t("assets.filterTool.stackSection.unstacked") },
                  { value: "stacked", title: t("assets.filterTool.stackSection.stacked") },
                  { value: "burst", title: t("assets.filterTool.stackSection.burst") },
                  { value: "manual", title: t("assets.filterTool.stackSection.manual") },
                ]}
                onChange={(value) => {
                  const next = value ? STACK_SELECTIONS[value as StackChoice] : { kinds: [] };
                  set("stackMembership", next.membership);
                  set("stackKinds", next.kinds);
                }}
              />
            </Section>
            <Section title={t("assets.filterTool.filenameSection.title")} locked={isLocked("filename")} active={draft().filenameValue.trim().length > 0} onClear={() => set("filenameValue", "")}>
              <View class="gap-2">
                <Select
                  size="sm"
                  label={t("assets.filterTool.filenameSection.title")}
                  disabled={isLocked("filename")}
                  value={draft().filenameOperator ?? "contains"}
                  options={[
                    { value: "contains", title: t("assets.filterTool.filenameSection.contains") },
                    { value: "matches", title: t("assets.filterTool.filenameSection.matches") },
                    { value: "starts_with", title: t("assets.filterTool.filenameSection.starts_with") },
                    { value: "ends_with", title: t("assets.filterTool.filenameSection.ends_with") },
                  ]}
                  onChange={(value) => set("filenameOperator", (value ?? "contains") as FilterDraft["filenameOperator"])}
                />
                <Field
                  size="sm"
                  hideLabel
                  label={t("assets.filterTool.filenameSection.placeholder")}
                  placeholder={t("assets.filterTool.filenameSection.placeholder")}
                  disabled={isLocked("filename")}
                  value={draft().filenameValue}
                  onChange={(value) => set("filenameValue", value)}
                  onSubmit={apply}
                />
              </View>
            </Section>
            <Section
              title={t("assets.filterTool.dateSection.title")}
              locked={isLocked("date")}
              active={Boolean(draft().dateFrom || draft().dateTo)}
              onClear={() => {
                set("dateFrom", "");
                set("dateTo", "");
              }}
            >
              <View class="flex-row gap-2">
                <View class="flex-1">
                  <Field label={t("assets.filterTool.dateSection.from")} placeholder="YYYY-MM-DD" disabled={isLocked("date")} value={draft().dateFrom} onChange={(v) => set("dateFrom", v.trim())} />
                </View>
                <View class="flex-1">
                  <Field label={t("assets.filterTool.dateSection.to")} placeholder="YYYY-MM-DD" disabled={isLocked("date")} value={draft().dateTo} onChange={(v) => set("dateTo", v.trim())} />
                </View>
              </View>
            </Section>
            <Section
              title={t("assets.filterTool.locationSection.title")}
              locked={isLocked("location")}
              active={Boolean(draft().location && !isZeroBBox(draft().location!))}
              onClear={() => set("location", undefined)}
            >
              <View class="gap-2">
                <View class="flex-row flex-wrap gap-2">
                  {(["north", "south", "east", "west"] as const).map((edge) => (
                    <View class="w-28">
                      <Field
                        label={t(`assets.filterTool.locationSection.${edge}_placeholder`)}
                        inputMode="text"
                        disabled={isLocked("location")}
                        value={draft().location ? String(draft().location![edge]) : ""}
                        onChange={(v) => {
                          const n = Number(v);
                          if (v.trim() !== "" && !Number.isFinite(n)) return;
                          set("location", { ...(draft().location ?? { north: 0, south: 0, east: 0, west: 0 }), [edge]: v.trim() === "" ? 0 : n });
                        }}
                      />
                    </View>
                  ))}
                </View>
                <Button size="sm" variant="ghost" label={t("assets.filterTool.locationSection.pick_on_map")} disabled={isLocked("location")} onPress={() => picking.set(!picking())} />
                <If when={offersLocation}>
                  <Button
                    size="sm"
                    label={locating() ? t("assets.filterTool.locationSection.locating") : t("assets.filterTool.locationSection.use_current_location")}
                    pending={locating()}
                    disabled={isLocked("location") || availability() !== "available"}
                    onPress={() => void locate()}
                  />
                </If>
                <If when={offersLocation && (availability() === "insecure" || availability() === "unsupported")}>
                  <Text class="text-xs text-fg-muted">
                    {availability() === "insecure" ? t("assets.filterTool.locationSection.secure_context_required") : t("assets.filterTool.locationSection.current_location_unsupported")}
                  </Text>
                </If>
                <If when={locationFailed()}>
                  <Text role="alert" class="text-xs text-danger">
                    {t("assets.filterTool.locationSection.current_location_error")}
                  </Text>
                </If>
                {picking() ? (
                  <View role="group" accessibilityLabel={t("assets.filterTool.locationSection.modal_title")} class="gap-2 rounded-md border border-border p-2">
                    <Text class="text-xs text-fg-muted">{t("assets.filterTool.locationSection.modal_description")}</Text>
                    <View class="flex-row gap-2">
                      <View class="flex-1">
                        <Field label={t("assets.filterTool.locationSection.center_lat")} inputMode="text" value={center().lat} onChange={(lat) => center.set({ ...center(), lat })} />
                      </View>
                      <View class="flex-1">
                        <Field label={t("assets.filterTool.locationSection.center_lon")} inputMode="text" value={center().lon} onChange={(lon) => center.set({ ...center(), lon })} />
                      </View>
                      <View class="w-24">
                        <Field label={t("assets.filterTool.locationSection.radius_km")} inputMode="text" value={center().radius} onChange={(radius) => center.set({ ...center(), radius })} />
                      </View>
                    </View>
                    <Button
                      size="sm"
                      label={t("assets.filterTool.locationSection.generate_bbox")}
                      disabled={![center().lat, center().lon, center().radius].every((v) => v.trim() !== "" && Number.isFinite(Number(v))) || Number(center().radius) <= 0}
                      onPress={() => {
                        set("location", centerToBBox(Number(center().lat), Number(center().lon), Number(center().radius)));
                        picking.set(false);
                      }}
                    />
                  </View>
                ) : null}
              </View>
            </Section>
            <Section title={t("assets.filterTool.cameraMakeSection.title")} locked={isLocked("camera_model")}>
              <Choice
                label={t("assets.filterTool.cameraMakeSection.title")}
                locked={isLocked("camera_model")}
                value={draft().cameraModel || undefined}
                options={cameras().map((value) => ({ value, title: value }))}
                onChange={(value) => set("cameraModel", value ?? "")}
              />
            </Section>
            <Section title={t("assets.filterTool.lensSection.title")} locked={isLocked("lens")}>
              <Choice
                label={t("assets.filterTool.lensSection.title")}
                locked={isLocked("lens")}
                value={draft().lens || undefined}
                options={lenses().map((value) => ({ value, title: value }))}
                onChange={(value) => set("lens", value ?? "")}
              />
            </Section>
            <Section title={t("assets.filterTool.tagSection.title")} locked={isLocked("tag_names")} active={draft().tagNames.length > 0} onClear={() => set("tagNames", [])}>
              <TagPicker
                label={t("assets.filterTool.tagSection.placeholder")}
                noResults={t("assets.filterTool.tagSection.no_results")}
                selected={draft().tagNames}
                locked={isLocked("tag_names")}
                onChange={(value) => set("tagNames", value)}
              />
            </Section>
          </View>
        </Scroll>
        <View class="flex-row items-center justify-between border-t border-border pt-2">
          <Button variant="ghost" size="sm" label={t("assets.filterTool.main.reset_button")} disabled={enabledCount() === 0} onPress={reset} />
          <Button variant="primary" size="sm" label={t("assets.filterTool.main.apply_button")} onPress={apply} />
        </View>
      </View>
    </Popover>
  );
}
