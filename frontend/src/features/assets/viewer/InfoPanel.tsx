// The viewer's info panel (web/'s FullScreenBasicInfo and its kind views):
// the file and when it was made, the format badges, the measurements as spec
// strips, the capture details, the coordinates, then the rating and
// description (edited in place, reverted on failure) and the tags; the place
// name, a photo's OCR text and field guide, and View EXIF (InfoExtras).
import { signal, Text, View } from "nsh";
import type { JSX } from "nsh/jsx-runtime";
import { t } from "nsh/i18n";
import { Badge, Field, Icon, IconButton, Spinner, TextArea } from "lumilio-ui";
import { formatBytes } from "../../../lib/format";
import { tn } from "../../../lib/i18n";
import { isPhotoMetadata, isVideoMetadata, type Asset, type PhotoSpecificMetadata, type VideoSpecificMetadata } from "../../../lib/assets";
import { effectiveLanguage } from "../../../lib/preferences";
import { toast } from "../../../lib/toast";
import { Checkbox } from "lumilio-ui/controls";
import { formatDuration } from "../model/mediaTypes";
import { addTag, isManualTag, loadTags, removeTag, updateDescription, updateRating, type AssetTag } from "./assetEdits";
import { formatCaptureStamp } from "./formatCapture";
import { ExifButton, FieldGuide, OCRSection, PlaceName } from "./InfoExtras";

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

function Section(props: { label: string; trailing?: JSX.Element | null; children: JSX.Element }) {
  return (
    <View class="gap-2">
      <View class="min-h-6 flex-row items-center justify-between gap-2">
        <Text role="header" accessibilityLevel={3} class="text-xs text-on-media-muted">{props.label}</Text>
        {props.trailing ?? null}
      </View>
      {props.children}
    </View>
  );
}

/** Label and value pairs in one row each; an absent value is left out. */
function Facts(props: { items: { label: string; value: string | null | undefined }[] }) {
  return (
    <View class="gap-1">
      {props.items
        .filter((item) => present(item.value))
        .map((item) => (
          <View selectable class="flex-row gap-3">
            <Text class="w-28 text-xs text-on-media-muted">{item.label}</Text>
            <Text class="min-w-0 flex-1 text-xs text-on-media">{item.value!}</Text>
          </View>
        ))}
    </View>
  );
}

/** web/'s SpecStrip: measurements side by side, each a value over its label. */
function SpecStrip(props: { items: { label: string; value: string | null }[] }) {
  const shown = () => props.items.filter((item) => item.value);
  return (
    <>
      {shown().length === 0 ? null : (
    <View class="flex-row gap-4">
      {shown().map((item) => (
        <View class="gap-0.5">
          <Text class="text-sm font-medium text-on-media">{item.value!}</Text>
          <Text class="text-xs text-on-media-muted">{item.label}</Text>
        </View>
      ))}
    </View>
      )}
    </>
  );
}

function Stars(props: { rating: number; onChange: (rating: number) => void; disabled: boolean }) {
  return (
    <View class="-ml-1.5 flex-row items-center">
      {[1, 2, 3, 4, 5].map((star) => (
        <View class={star <= props.rating ? "text-on-media" : "text-on-media-muted"}>
          <IconButton size="sm" label={tn("rating.stars", star)} icon={<Icon name="lucide/star" />} disabled={props.disabled} onPress={() => props.onChange(star)} />
        </View>
      ))}
      <View class="text-on-media-muted">
        <IconButton size="sm" label={t("rating.unrated")} icon={<Icon name="lucide/x" />} disabled={props.disabled || props.rating === 0} onPress={() => props.onChange(0)} />
      </View>
    </View>
  );
}

function Tags(props: { assetId: string }) {
  const tags = signal<AssetTag[] | null>(null);
  const draft = signal("");
  const refresh = () => void loadTags(props.assetId).then((next) => tags.set(next), () => tags.set([]));
  refresh();
  const add = async () => {
    const name = draft().trim();
    if (!name) return;
    try {
      await addTag(props.assetId, name);
      draft.set("");
      refresh();
    } catch {
      toast(t("assets.tags.addError"), { tone: "danger" });
    }
  };
  return (
    <Section label={t("assets.tags.title")}>
      <View class="gap-2">
        {tags() === null ? (
          <Spinner size={12} label={t("assets.tags.loading")} />
        ) : tags()!.length === 0 ? (
          <Text class="text-sm text-on-media-muted">{t("assets.tags.empty")}</Text>
        ) : (
          <View class="flex-row flex-wrap gap-1.5">
            {tags()!.map((tag) =>
              isManualTag(tag) ? (
                // web/'s picker: a hand-added tag is a checked toggle, unchecked to remove.
                <Checkbox
                  label={tag.tag_name}
                  checked
                  onChange={() => void removeTag(props.assetId, tag.tag_id).then(refresh, () => toast(t("assets.tags.removeError"), { tone: "danger" }))}
                />
              ) : (
                <Badge>{tag.tag_name}</Badge>
              ),
            )}
          </View>
        )}
        <View class="flex-row items-center gap-1.5">
          <View class="flex-1">
            <Field label={t("assets.tags.add")} placeholder={t("assets.tags.searchPlaceholder")} value={draft()} onChange={(value) => draft.set(value)} onSubmit={() => void add()} />
          </View>
          <View class="text-on-media">
            <IconButton size="sm" label={t("assets.tags.add")} icon={<Icon name="lucide/plus" />} onPress={() => void add()} />
          </View>
        </View>
      </View>
    </Section>
  );
}

/** The panel for one asset; `onChange` reports an edit that saved. */
export function InfoPanel(props: { asset: Asset; onChange?: (asset: Asset) => void }) {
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

  const photo = () => (isPhotoMetadata(props.asset.type, props.asset.specific_metadata as never) ? (props.asset.specific_metadata as PhotoSpecificMetadata) : null);
  const video = () => (isVideoMetadata(props.asset.type, props.asset.specific_metadata as never) ? (props.asset.specific_metadata as VideoSpecificMetadata) : null);
  const taken = () => props.asset.taken_time || props.asset.upload_time;
  const size = () => (props.asset.width && props.asset.height ? { width: props.asset.width, height: props.asset.height } : null);
  const hasGPS = () => typeof props.asset.gps_latitude === "number" && typeof props.asset.gps_longitude === "number";

  return (
    <View testID="viewer-info" accessibilityLabel={t("assets.viewer.info")} class="gap-5 p-4">
      <View selectable class="gap-0.5">
        <Text class="text-sm font-medium text-on-media">{props.asset.original_filename || t("assets.fullScreenBasicInfo.unknown_file")}</Text>
        {taken() ? (
          <Text class="text-sm text-on-media-muted">{formatCaptureStamp(taken(), props.asset.capture_offset_minutes, effectiveLanguage(), "medium")}</Text>
        ) : null}
      </View>
      <View class="flex-row flex-wrap gap-1.5">
        {photo()?.is_raw ? <Badge>{t("assets.photoInfoView.raw_badge")}</Badge> : null}
        {formatFromMime(props.asset.mime_type) ? <Badge>{formatFromMime(props.asset.mime_type)!}</Badge> : null}
      </View>
      <View class="gap-3 rounded-lg border border-on-media-border p-3">
        <SpecStrip
          items={[
            { label: t("assets.info.resolution"), value: size() ? `${((size()!.width * size()!.height) / 1_000_000).toFixed(1)} MP` : null },
            { label: t("assets.info.dimensions"), value: size() ? `${size()!.width} × ${size()!.height}` : null },
            { label: t("assets.info.size"), value: props.asset.file_size ? formatBytes(props.asset.file_size, 1) : null },
          ]}
        />
        {photo() ? (
          <SpecStrip
            items={[
              { label: t("assets.info.iso"), value: present(photo()!.iso_speed) ? String(photo()!.iso_speed) : null },
              { label: t("assets.info.focalLength"), value: present(photo()!.focal_length) ? `${photo()!.focal_length} mm` : null },
              { label: t("assets.info.aperture"), value: present(photo()!.f_number) ? `ƒ${photo()!.f_number}` : null },
              { label: t("assets.info.shutter"), value: present(photo()!.exposure_time) ? `${photo()!.exposure_time} ${t("assets.photoInfoView.exposure_suffix")}` : null },
            ]}
          />
        ) : null}
        {video() || props.asset.duration ? (
          <SpecStrip items={[{ label: t("assets.info.duration"), value: props.asset.duration ? formatDuration(props.asset.duration) : null }]} />
        ) : null}
      </View>
      {photo() ? (
        <Facts
          items={[
            { label: t("assets.info.camera"), value: cameraName(photo()!.camera_make, photo()!.camera_model) },
            { label: t("assets.info.lens"), value: photo()!.lens_model },
            {
              label: t("assets.info.exposureBias"),
              value: present(photo()!.exposure_compensation) ? `${photo()!.exposure_compensation} ${t("assets.photoInfoView.ev_suffix")}` : null,
            },
          ]}
        />
      ) : null}
      {hasGPS() ? (
        <Section label={t("assets.basicInfo.location")}>
          <View class="flex-row gap-3">
            <Text class="w-24 text-xs text-on-media-muted">{t("assets.info.place")}</Text>
            {[`${props.asset.gps_latitude},${props.asset.gps_longitude}`].map(() => (
              <PlaceName latitude={props.asset.gps_latitude!} longitude={props.asset.gps_longitude!} />
            ))}
          </View>
          <Facts
            items={[
              { label: t("assets.basicInfo.latitude"), value: props.asset.gps_latitude!.toFixed(6) },
              { label: t("assets.basicInfo.longitude"), value: props.asset.gps_longitude!.toFixed(6) },
            ]}
          />
        </Section>
      ) : null}
      <Section label={t("assets.info.rating")}>
        <Stars
          rating={shownRating()}
          disabled={busy()}
          onChange={(next) => void edit(next, rating, () => updateRating(props.asset.asset_id, next), { rating: next })}
        />
      </Section>
      <Section label={t("assets.basicInfo.description")}>
        <TextArea
          label={t("assets.basicInfo.description")}
          placeholder={t("assets.basicInfo.descriptionPlaceholder")}
          maxLength={500}
          disabled={busy()}
          value={shownDescription()}
          onCommit={(next) =>
            void edit(next, description, () => updateDescription(props.asset.asset_id, next), {
              specific_metadata: { ...(props.asset.specific_metadata ?? {}), description: next } as Asset["specific_metadata"],
            })
          }
        />
      </Section>
      <Tags assetId={props.asset.asset_id} />
      {/* Mounted per asset: another photo reads its own. */}
      {[props.asset.asset_id].map((id) => (
        <View class="gap-4">
          {props.asset.type === "PHOTO" ? <OCRSection assetId={id} /> : null}
          {props.asset.type === "PHOTO" ? <FieldGuide assetId={id} /> : null}
          <ExifButton assetId={id} />
        </View>
      ))}
    </View>
  );
}
