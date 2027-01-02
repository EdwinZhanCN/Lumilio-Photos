// The viewer's info panel (web/'s FullScreenBasicInfo and its kind views,
// PhotoInfoView, VideoInfoView and AudioInfoView): the file and when it was
// made, the format badges, the measurements as spec strips in one hairline
// box, the rest as a definition list (a fact the asset does not carry is a
// dash), a photo's place, then the rating and description (edited in place,
// reverted on failure) and the tags (web/'s TagList: read-only badges, the
// hand-added ones managed in a popover); a photo's OCR text and View EXIF;
// then the field guide (InfoExtras). The viewer is always dark: the panel
// takes the media roles where web/ scopes its dark theme.
import { computed, effect, signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Badge, Field, Icon, IconButton, LabelText, Pressable, Spinner, TextArea, TextLink } from "lumilio-ui";
import { motion } from "lumilio-ui/motion";
import { Popover } from "lumilio-ui/overlays";
import { DefinitionList, type DefinitionListItem } from "../../../components/ledger";
import { formatBytes } from "../../../lib/format";
import { tn } from "../../../lib/i18n";
import { assetUrls, isAudioMetadata, isPhotoMetadata, isVideoMetadata, type Asset, type AudioSpecificMetadata, type PhotoSpecificMetadata, type VideoSpecificMetadata } from "../../../lib/assets";
import { effectiveLanguage } from "../../../lib/preferences";
import { MapView } from "../../../platform/map";
import { api } from "../../../lib/session";
import { toast } from "../../../lib/toast";
import { addTag, isManualTag, loadPlacement, loadRegions, loadTags, removeTag, updateDescription, updateRating, type AssetPlacement, type AssetRegion, type AssetTag } from "./assetEdits";
import { canSeeSubjects, subjectOnMap } from "../../subjects/paths";
import { formatCaptureStamp } from "./formatCapture";
import { ExifButton, FieldGuide, InfoSection, OCRSection, PlaceName } from "./InfoExtras";

const present = (value: unknown): value is string | number => value !== undefined && value !== null && value !== "";

/** web/'s cameraName: the make is dropped when the model already starts with it. */
export function cameraName(make?: string, model?: string): string | null {
  if (!model) return make || null;
  if (make && !model.toLowerCase().startsWith(make.toLowerCase())) return `${make} ${model}`;
  return model;
}

/** web/'s formatFromMime: "image/jpeg" is "JPEG". */
export function formatFromMime(mime?: string): string | null {
  const subtype = mime?.split("/")[1]?.split(";")[0]?.replace(/^x-/, "");
  return subtype ? subtype.toUpperCase() : null;
}

/** web/'s InfoParts formatDuration: m:ss, or h:mm:ss from an hour; nothing for none. */
export function formatInfoDuration(seconds?: number | null): string | null {
  if (!seconds || seconds <= 0) return null;
  const whole = Math.round(seconds);
  const h = Math.floor(whole / 3600);
  const m = Math.floor((whole % 3600) / 60);
  const s = String(whole % 60).padStart(2, "0");
  return h > 0 ? `${h}:${String(m).padStart(2, "0")}:${s}` : `${m}:${s}`;
}

type Measure = { label: string; value: string | number | null | undefined };

/**
 * web/'s SpecStrip on a dark panel: equal slots of at most 120 px on one line,
 * each an archive label over its value; an absent value keeps its slot as a dash.
 */
function MeasureStrip(props: { items: Measure[] }) {
  return (
    <View class="flex-row gap-x-4">
      {props.items.map((item) => (
        <View class="min-w-0 flex-1 gap-0.5" style={{ maxWidth: 120 }}>
          <LabelText tone="onMedia" class="truncate">
            {item.label}
          </LabelText>
          <Text class={`truncate tabular-nums text-sm font-medium ${present(item.value) ? "text-on-media" : "text-on-media-muted"}`}>{present(item.value) ? String(item.value) : "—"}</Text>
        </View>
      ))}
    </View>
  );
}

/** web/'s MeasureBox: the strips inside one hairline outline, a hairline between them. */
function MeasureBox(props: { strips: Measure[][] }) {
  return (
    <View class="gap-3 rounded-lg border border-on-media-border p-3">
      {props.strips.map((strip, index) => (
        <View class={index > 0 ? "border-t border-on-media-border pt-3" : ""}>
          <MeasureStrip items={strip} />
        </View>
      ))}
    </View>
  );
}

const mono = (value: string) => (
  <View selectable>
    <Text class="font-mono text-xs text-on-media">{value}</Text>
  </View>
);

/**
 * web/'s Rating: five stars and a way back to unrated. Neutral: a rating is a
 * fact, not a selection, so a rated star is lit, never filled with a colour.
 */
function Stars(props: { rating: number; onChange: (rating: number) => void; disabled: boolean }) {
  const star = `group size-7 items-center justify-center rounded-md ${motion.colors} hover:bg-on-media-hover active:bg-on-media-hover`;
  return (
    <View class="-ml-1.5 flex-row items-center">
      {[1, 2, 3, 4, 5].map((value) => (
        <Pressable label={tn("rating.stars", value)} pressed={value <= props.rating} disabled={props.disabled} onPress={() => props.onChange(value)} class={star}>
          <Icon name="lucide/star" filled={value <= props.rating} class={value <= props.rating ? "text-on-media" : "text-on-media-muted group-hover:text-on-media"} />
        </Pressable>
      ))}
      <Pressable label={t("rating.unrated")} disabled={props.disabled || props.rating === 0} onPress={() => props.onChange(0)} class={star}>
        <Icon name="lucide/x" class="text-on-media-muted group-hover:text-on-media" />
      </Pressable>
    </View>
  );
}

type TagSuggestion = { tag_id?: number; tag_name?: string };

/** One row of the tag picker (web/'s full-width ghost `sm` button, its label at the start). */
function PickerRow(props: { label: string; icon?: "lucide/check" | "lucide/plus"; indent?: boolean; onPress: () => void }) {
  return (
    <Pressable
      label={props.label}
      onPress={props.onPress}
      class={`group h-7 w-full flex-row items-center gap-1.5 rounded-md px-2.5 ${motion.colors} hover:bg-hover active:bg-active ${props.indent ? "pl-7" : ""}`}
    >
      <If when={props.icon}>
        <View class="text-fg-muted group-hover:text-fg">
          <Icon name={props.icon!} size={16} />
        </View>
      </If>
      <Text class="min-w-0 shrink truncate text-sm font-medium text-fg-muted group-hover:text-fg">{props.label}</Text>
    </Pressable>
  );
}

/**
 * web/'s TagList: every tag as a badge; the hand-added ones are managed in a
 * popover (search the library, press a checked tag to remove it, create a new
 * one). Tags the classifier wrote are read-only.
 */
function Tags(props: { assetId: string }) {
  const tags = signal<AssetTag[] | null>(null);
  const open = signal(false);
  const query = signal("");
  const suggestions = signal<TagSuggestion[]>([]);
  const searching = signal(false);
  let searchToken = 0;
  const refresh = () =>
    void loadTags(props.assetId).then(
      (next) => tags.set(next),
      () => tags.set([]),
    );
  refresh();
  const search = (q: string) => {
    const token = ++searchToken;
    searching.set(true);
    void api.GET("/api/v1/assets/tags" as never, { params: { query: { q, limit: 20 } } } as never).then(
      ({ data }: { data?: unknown }) => {
        if (token !== searchToken) return;
        suggestions.set((data as { tags?: TagSuggestion[] } | undefined)?.tags ?? []);
        searching.set(false);
      },
      () => {
        if (token === searchToken) searching.set(false);
      },
    );
  };
  const manual = computed(() => (tags() ?? []).filter(isManualTag));
  const offered = computed(() => {
    const applied = new Set((tags() ?? []).map((tag) => tag.tag_id));
    return suggestions().filter((tag) => tag.tag_id != null && !applied.has(Number(tag.tag_id)));
  });
  const trimmed = () => query().trim();
  const showCreate = computed(() => {
    const name = trimmed().toLowerCase();
    if (!name) return false;
    if ((tags() ?? []).some((tag) => (tag.tag_name ?? "").toLowerCase() === name)) return false;
    return !offered().some((tag) => (tag.tag_name ?? "").toLowerCase() === name);
  });
  const add = async (name: string) => {
    if (!name) return;
    try {
      await addTag(props.assetId, name);
      refresh();
    } catch {
      toast(t("assets.tags.addError"), { tone: "danger" });
    }
  };
  const remove = (tagId: number) => void removeTag(props.assetId, tagId).then(refresh, () => toast(t("assets.tags.removeError"), { tone: "danger" }));
  const create = async () => {
    const name = trimmed();
    if (!name) return;
    await add(name);
    query.set("");
    search("");
  };
  const submit = () => {
    if (showCreate()) void create();
    else if (offered()[0]?.tag_name) void add(offered()[0]!.tag_name!);
  };
  return (
    <InfoSection
      label={t("assets.tags.title")}
      trailing={
        <Popover
          align="end"
          open={open()}
          onOpenChange={(next) => {
            query.set("");
            open.set(next);
            if (next) search("");
          }}
          trigger={<IconButton size="sm" onMedia label={t("assets.tags.add")} icon={<Icon name="lucide/plus" />} pressed={open()} onPress={() => undefined} />}
        >
          <View class="w-64 gap-2">
            <Field
              size="sm"
              hideLabel
              autoFocus
              label={t("assets.tags.searchPlaceholder")}
              placeholder={t("assets.tags.searchPlaceholder")}
              value={query()}
              onChange={(value) => {
                query.set(value);
                search(value.trim());
              }}
              onSubmit={submit}
            />
            <View class="gap-0.5">
              <Each of={manual()} key={(tag) => tag.tag_id}>
                {(tag) => <PickerRow icon="lucide/check" label={tag().tag_name ?? ""} onPress={() => remove(Number(tag().tag_id))} />}
              </Each>
              <Each of={offered()} key={(tag) => tag.tag_id}>
                {(tag) => <PickerRow indent label={tag().tag_name ?? ""} onPress={() => void add(tag().tag_name ?? "")} />}
              </Each>
              <If when={showCreate()}>
                <PickerRow icon="lucide/plus" label={`${t("assets.tags.create")} ${trimmed()}`} onPress={() => void create()} />
              </If>
            </View>
            {searching() ? (
              <View class="flex-row items-center gap-2">
                <Spinner size={12} label={t("assets.tags.loading")} />
                <Text class="text-xs text-fg-subtle">{t("assets.tags.loading")}</Text>
              </View>
            ) : !showCreate() && offered().length === 0 && manual().length === 0 ? (
              <Text class="text-xs text-fg-subtle">{t("assets.tags.noResults")}</Text>
            ) : null}
          </View>
        </Popover>
      }
    >
      {tags() === null ? (
        <Spinner size={12} label={t("assets.tags.loading")} />
      ) : tags()!.length === 0 ? (
        <Text class="text-sm text-on-media-muted">{t("assets.tags.empty")}</Text>
      ) : (
        <View class="flex-row flex-wrap gap-1.5">
          <Each of={tags()!} key={(tag) => tag.tag_id}>
            {(tag) => <Badge>{tag().tag_name ?? ""}</Badge>}
          </Each>
        </View>
      )}
    </InfoSection>
  );
}

/** The panel for one asset; `onChange` reports an edit that saved; `navigate` lets OCR point to Processing. */
export function InfoPanel(props: { asset: Asset; onChange?: (asset: Asset) => void; navigate?: (path: string) => void }) {
  // Optimistic: shown at once, reverted when the Server refuses.
  const rating = signal<number | null>(null);
  const description = signal<string | null>(null);
  const busy = signal(false);
  const shownRating = () => rating() ?? props.asset.rating ?? 0;
  const shownDescription = () => description() ?? (props.asset.specific_metadata as { description?: string } | undefined)?.description ?? "";

  async function edit<T>(value: T, local: { set: (v: T | null) => void }, save: () => Promise<void>, patch: Partial<Asset>) {
    if (busy()) return;
    busy.set(true);
    local.set(value);
    try {
      await save();
      props.onChange?.({ ...props.asset, ...patch });
    } catch {
      local.set(null);
      toast(t("bulk.updateError"), { tone: "danger" });
    } finally {
      busy.set(false);
    }
  }

  const kind = (): "photo" | "video" | "audio" | "other" =>
    isPhotoMetadata(props.asset.type, props.asset.specific_metadata as never)
      ? "photo"
      : isVideoMetadata(props.asset.type, props.asset.specific_metadata as never)
        ? "video"
        : isAudioMetadata(props.asset.type, props.asset.specific_metadata as never)
          ? "audio"
          : "other";
  const photo = () => (props.asset.specific_metadata ?? {}) as PhotoSpecificMetadata;
  const video = () => (props.asset.specific_metadata ?? {}) as VideoSpecificMetadata;
  const audio = () => (props.asset.specific_metadata ?? {}) as AudioSpecificMetadata;
  // A track has no capture time: web/'s audio view reads when it was uploaded.
  const time = () => {
    if (kind() === "other") return "";
    const value = kind() === "audio" ? props.asset.upload_time : props.asset.taken_time || props.asset.upload_time;
    return value ? formatCaptureStamp(value, kind() === "audio" ? null : props.asset.capture_offset_minutes, effectiveLanguage(), "medium") : "";
  };
  const dimensions = () => (props.asset.width && props.asset.height ? `${props.asset.width} × ${props.asset.height}` : null);
  const size = () => (props.asset.file_size ? formatBytes(props.asset.file_size, 1) : null);
  const hasGPS = () => typeof props.asset.gps_latitude === "number" && typeof props.asset.gps_longitude === "number";
  const format = () => formatFromMime(props.asset.mime_type);
  const channels = () => {
    const count = audio().channels;
    if (!count) return null;
    return count === 1 ? t("assets.audioInfoView.channels_mono") : count === 2 ? t("assets.audioInfoView.channels_stereo") : tn("assets.audioInfoView.channels_count", count);
  };

  const badges = (): string[] => {
    const kindBadge =
      kind() === "video"
        ? [t("assets.videoInfoView.video_badge")]
        : kind() === "audio"
          ? [t("assets.audioInfoView.audio_badge")]
          : kind() === "other"
            ? [t("assets.fullScreenBasicInfo.unknown_asset_type")]
            : [];
    const raw = kind() === "photo" && photo().is_raw ? [t("assets.photoInfoView.raw_badge")] : [];
    return [...raw, ...kindBadge, ...(kind() !== "other" && format() ? [format()!] : [])];
  };

  const strips = (): Measure[][] => {
    switch (kind()) {
      case "photo": {
        const m = photo();
        return [
          [
            { label: t("assets.info.resolution"), value: props.asset.width && props.asset.height ? `${((props.asset.width * props.asset.height) / 1_000_000).toFixed(1)} MP` : null },
            { label: t("assets.info.dimensions"), value: dimensions() },
            { label: t("assets.info.size"), value: size() },
          ],
          [
            { label: t("assets.info.iso"), value: present(m.iso_speed) ? m.iso_speed : null },
            { label: t("assets.info.focalLength"), value: present(m.focal_length) ? `${m.focal_length} mm` : null },
            { label: t("assets.info.aperture"), value: present(m.f_number) ? `ƒ${m.f_number}` : null },
            { label: t("assets.info.shutter"), value: present(m.exposure_time) ? `${m.exposure_time} ${t("assets.photoInfoView.exposure_suffix")}` : null },
          ],
        ];
      }
      case "video": {
        const m = video();
        return [
          [
            { label: t("assets.info.dimensions"), value: dimensions() },
            { label: t("assets.info.duration"), value: formatInfoDuration(props.asset.duration) },
            { label: t("assets.info.size"), value: size() },
          ],
          [
            { label: t("assets.info.codec"), value: m.codec },
            { label: t("assets.info.bitrate"), value: m.bitrate ? `${(m.bitrate / 1_000_000).toFixed(1)} Mbps` : null },
            { label: t("assets.info.frameRate"), value: m.frame_rate ? `${m.frame_rate.toFixed(0)} fps` : null },
          ],
        ];
      }
      case "audio": {
        const m = audio();
        return [
          [
            { label: t("assets.info.duration"), value: formatInfoDuration(props.asset.duration) },
            { label: t("assets.info.size"), value: size() },
            { label: t("assets.info.codec"), value: m.codec },
          ],
          [
            { label: t("assets.info.bitrate"), value: m.bitrate ? `${(m.bitrate / 1000).toFixed(0)} kbps` : null },
            { label: t("assets.info.sampleRate"), value: m.sample_rate ? `${(m.sample_rate / 1000).toFixed(1)} kHz` : null },
            { label: t("assets.info.channels"), value: channels() },
          ],
        ];
      }
      default:
        return [];
    }
  };

  // Where the file is comes with the asset's detail, not with the list the
  // viewer opens from: a dash until it answers, and when it does not.
  const placed = signal<{ id: string; at: AssetPlacement | null } | null>(null);
  effect(() => {
    const id = props.asset.asset_id;
    void loadPlacement(id).then(
      (at) => {
        if (id === props.asset.asset_id) placed.set({ id, at });
      },
      () => undefined,
    );
  });
  const placement = (): DefinitionListItem[] => {
    const at = placed()?.id === props.asset.asset_id ? placed()!.at : null;
    return [
      { label: t("assets.info.repository"), value: at ? (at.is_primary ? t("productTerms.primaryRepository") : at.repository_name) : null },
      { label: t("assets.info.path"), value: at ? mono(at.path) : null },
    ];
  };
  // The subjects it is in, each a way to the map; no row for an asset in none.
  const around = signal<{ id: string; regions: AssetRegion[] } | null>(null);
  effect(() => {
    const id = props.asset.asset_id;
    if (!canSeeSubjects() || !props.navigate) return;
    void loadRegions(id).then(
      (regions) => {
        if (id === props.asset.asset_id) around.set({ id, regions });
      },
      () => undefined,
    );
  });
  const subjects = (): DefinitionListItem[] => {
    const language = effectiveLanguage().startsWith("zh") ? "zh" : "en";
    const regions = around()?.id === props.asset.asset_id ? around()!.regions : [];
    // What is inside a hidden one is hidden with it.
    const covered = regions.findIndex(({ hidden }) => hidden);
    const named = regions.slice(0, covered < 0 ? undefined : covered).map(({ id, custom_name, name }) => ({ id, name: custom_name ?? name?.[language] ?? "" }));
    const links = named.filter(({ name }) => name);
    if (links.length === 0) return [];
    return [
      {
        label: t("assets.info.subject"),
        value: (
          <View class="flex-row flex-wrap gap-x-3">
            {links.map(({ id, name }) => (
              <TextLink tone="onMedia" label={name} onPress={() => props.navigate!(subjectOnMap(id))} />
            ))}
          </View>
        ),
      },
    ];
  };
  const facts = (): DefinitionListItem[] => {
    switch (kind()) {
      case "photo": {
        const m = photo();
        return [
          ...subjects(),
          { label: t("assets.info.camera"), value: cameraName(m.camera_make, m.camera_model) },
          { label: t("assets.info.lens"), value: m.lens_model },
          { label: t("assets.info.exposureBias"), value: present(m.exposure_compensation) ? `${m.exposure_compensation} ${t("assets.photoInfoView.ev_suffix")}` : null },
          ...placement(),
        ];
      }
      case "video": {
        const m = video();
        return [
          ...subjects(),
          { label: t("assets.info.camera"), value: cameraName(m.camera_make, m.camera_model) },
          ...(hasGPS() ? [{ label: t("assets.videoInfoView.recording_location"), value: mono(`${props.asset.gps_latitude!.toFixed(4)}, ${props.asset.gps_longitude!.toFixed(4)}`) }] : []),
          ...placement(),
        ];
      }
      case "audio": {
        const m = audio();
        return [
          { label: t("assets.info.trackTitle"), value: m.title },
          { label: t("assets.info.artist"), value: m.artist },
          { label: t("assets.info.album"), value: m.album },
          { label: t("assets.info.genre"), value: m.genre },
          { label: t("assets.info.year"), value: m.year },
          ...placement(),
        ];
      }
      default:
        return [
          { label: t("assets.info.type"), value: props.asset.mime_type || t("assets.fullScreenBasicInfo.unknown_type") },
          { label: t("assets.info.size"), value: props.asset.file_size ? `${(props.asset.file_size / 1024 / 1024).toFixed(1)} MB` : null },
        ];
    }
  };

  return (
    <View testID="viewer-info" accessibilityLabel={t("assets.viewer.info")} class="gap-4">
      <View selectable class="gap-0.5">
        <Text class="text-sm font-medium text-on-media">{props.asset.original_filename || t("assets.fullScreenBasicInfo.unknown_file")}</Text>
        <If when={time()}>
          <Text class="text-sm text-on-media-muted">{time()}</Text>
        </If>
      </View>
      <If when={badges().length > 0}>
        <View class="flex-row flex-wrap gap-1.5">
          {badges().map((badge) => (
            <Badge>{badge}</Badge>
          ))}
        </View>
      </If>
      <If when={strips().length > 0}>
        <MeasureBox strips={strips()} />
      </If>
      <DefinitionList onMedia items={facts()} />
      <If when={kind() === "photo" && hasGPS()}>
        <InfoSection label={t("assets.basicInfo.location")}>
          <DefinitionList
            onMedia
            items={[
              { label: t("assets.info.place"), value: <PlaceName latitude={props.asset.gps_latitude!} longitude={props.asset.gps_longitude!} /> },
              { label: t("assets.basicInfo.latitude"), value: mono(props.asset.gps_latitude!.toFixed(6)) },
              { label: t("assets.basicInfo.longitude"), value: mono(props.asset.gps_longitude!.toFixed(6)) },
            ]}
          />
          {/* web/'s PhotoInfoView map: the photograph's marker, Leaflet's zoom buttons. */}
          <View class="h-48 overflow-hidden rounded-lg border border-on-media-border">
            <MapView
              testID="info-map"
              class="flex-1"
              single
              zoomControl
              rounded
              photos={[
                {
                  id: props.asset.asset_id,
                  lat: props.asset.gps_latitude!,
                  lng: props.asset.gps_longitude!,
                  title: props.asset.original_filename ?? "",
                  thumb: assetUrls.thumbnail(props.asset.asset_id, "small"),
                },
              ]}
            />
          </View>
        </InfoSection>
      </If>
      <If when={kind() !== "other"}>
        <InfoSection label={t("assets.info.rating")}>
          <Stars rating={shownRating()} disabled={busy()} onChange={(next) => void edit(next, rating, () => updateRating(props.asset.asset_id, next), { rating: next })} />
        </InfoSection>
        <InfoSection label={t("assets.basicInfo.description")}>
          <TextArea
            label={t("assets.basicInfo.description")}
            placeholder={t("assets.basicInfo.descriptionPlaceholder")}
            maxLength={500}
            rows={3}
            disabled={busy()}
            value={shownDescription()}
            onCommit={(next) =>
              void edit(next, description, () => updateDescription(props.asset.asset_id, next), {
                specific_metadata: { ...props.asset.specific_metadata, description: next } as Asset["specific_metadata"],
              })
            }
          />
        </InfoSection>
      </If>
      {/* Mounted per asset: another asset reads its own. */}
      {[props.asset.asset_id].map((id) => (
        <View class="gap-4">
          <If when={kind() !== "other"}>
            <Tags assetId={id} />
          </If>
          <If when={kind() === "photo"}>
            <OCRSection assetId={id} navigate={props.navigate} />
            <ExifButton assetId={id} disabled={busy()} />
            <FieldGuide assetId={id} />
          </If>
        </View>
      ))}
    </View>
  );
}
