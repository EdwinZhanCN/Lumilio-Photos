// web/'s DevelopSections (geometry, then the Light / Color / Detail slider
// groups, Detail folded), CropPanel (the aspect constraint and Reset crop;
// the box itself is dragged on the photo) and InfoPanel (the file's facts and
// the capture facts), for Studio's docked panel.
import { Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Button, Icon, LabelText, Pressable } from "lumilio-ui";
import { motion } from "lumilio-ui/motion";
import { Select } from "lumilio-ui/controls";
import { Tooltip } from "lumilio-ui/overlays";
import { DefinitionList } from "../../components/ledger";
import { ASPECT_PRESETS } from "./cropMath";
import { DEFAULT_ADJUSTMENTS, DEVELOP_GROUPS, isModified, type AdjustmentKey, type Adjustments } from "./developConfig";
import { FieldLabel, PanelSection, ValueSlider } from "./PanelParts";

function groupTitle(id: "light" | "color" | "detail"): string {
  switch (id) {
    case "color":
      return t("studio.develop.color");
    case "detail":
      return t("studio.develop.detail");
    default:
      return t("studio.develop.light");
  }
}

/** web/'s outline icon button stretched across a grid cell (lumilio-ui's IconButton is square). */
function GeometryButton(props: { label: string; icon: "lucide/rotate-ccw" | "lucide/rotate-cw" | "lucide/flip-horizontal-2" | "lucide/flip-vertical-2"; pressed?: boolean; onPress: () => void }) {
  return (
    <View class="flex-1">
      <Tooltip text={props.label}>
        <Pressable
          label={props.label}
          pressed={props.pressed}
          onPress={props.onPress}
          class={`h-8 items-center justify-center rounded-md border border-border-strong ${motion.colors} hover:bg-hover active:bg-active`}
        >
          <View class={props.pressed ? "text-accent-text" : "text-fg"}>
            <Icon name={props.icon} />
          </View>
        </Pressable>
      </Tooltip>
    </View>
  );
}

export function DevelopSections(props: {
  adjustments: () => Adjustments;
  onAdjustmentChange: (key: AdjustmentKey, value: number) => void;
  onGeometryChange: (patch: Partial<Pick<Adjustments, "rotation" | "flipHorizontal" | "flipVertical">>) => void;
}) {
  const a = () => props.adjustments();
  return (
    <>
      <PanelSection title={t("studio.develop.geometry")} modified={a().rotation !== 0 || a().flipHorizontal || a().flipVertical} defaultOpen>
        <View class="flex-row gap-2">
          <GeometryButton label={t("studio.develop.rotateLeft")} icon="lucide/rotate-ccw" onPress={() => props.onGeometryChange({ rotation: (a().rotation + 270) % 360 })} />
          <GeometryButton label={t("studio.develop.rotateRight")} icon="lucide/rotate-cw" onPress={() => props.onGeometryChange({ rotation: (a().rotation + 90) % 360 })} />
          <GeometryButton
            label={t("studio.develop.flipHorizontal")}
            icon="lucide/flip-horizontal-2"
            pressed={a().flipHorizontal}
            onPress={() => props.onGeometryChange({ flipHorizontal: !a().flipHorizontal })}
          />
          <GeometryButton
            label={t("studio.develop.flipVertical")}
            icon="lucide/flip-vertical-2"
            pressed={a().flipVertical}
            onPress={() => props.onGeometryChange({ flipVertical: !a().flipVertical })}
          />
        </View>
        <View class="mt-2 flex-row items-center justify-between">
          <Text class="text-xs text-fg-subtle">{t("studio.develop.rotation")}</Text>
          <Text class="tabular-nums text-xs text-fg-subtle">{`${a().rotation}°`}</Text>
        </View>
      </PanelSection>
      {/* The hint follows, so Detail keeps its hairline as in web/. */}
      {DEVELOP_GROUPS.map((group) => (
        <PanelSection title={groupTitle(group.id)} modified={group.controls.some((control) => isModified(control, a()[control.key]))} defaultOpen={group.id !== "detail"}>
          {group.controls.map((control) => (
            <ValueSlider
              label={t(`studio.develop.${control.key}`)}
              value={a()[control.key]}
              defaultValue={DEFAULT_ADJUSTMENTS[control.key]}
              min={control.min}
              max={control.max}
              step={control.step}
              modified={isModified(control, a()[control.key])}
              onChange={(value) => props.onAdjustmentChange(control.key, value)}
            />
          ))}
        </PanelSection>
      ))}
      <Text class="text-xs text-fg-subtle">{t("studio.develop.hint")}</Text>
    </>
  );
}

export function CropPanel(props: { aspectKey: string; onAspectChange: (key: string) => void; onReset: () => void }) {
  return (
    <View class="gap-3">
      <View class="gap-1.5">
        <FieldLabel>{t("studio.crop.aspect")}</FieldLabel>
        <Select
          label={t("studio.crop.aspect")}
          value={props.aspectKey}
          onChange={(value) => props.onAspectChange(value ?? "free")}
          options={ASPECT_PRESETS.map((preset) => ({
            value: preset.key,
            title: preset.key === "free" ? t("studio.crop.free") : preset.key === "original" ? t("studio.crop.original") : preset.label,
          }))}
        />
        <Text class="text-xs text-fg-muted">{t("studio.crop.hint")}</Text>
      </View>
      <View class="self-start">
        <Button variant="ghost" leadingIcon="lucide/rotate-ccw" label={t("studio.crop.reset")} onPress={props.onReset} />
      </View>
    </View>
  );
}

export type ExifRowKey = "camera" | "lens" | "iso" | "aperture" | "shutter" | "focalLength" | "captured";
export type AssetExifRow = { key: ExifRowKey; value: string };

// web/'s exifRows.ts: the capture facts the Info view shows, in reading order.
const FIELDS: [ExifRowKey, string[]][] = [
  ["camera", ["Model", "CameraModelName", "Make", "EXIF:Model", "Exif.Image.Model"]],
  ["lens", ["LensModel", "Lens", "EXIF:LensModel", "Exif.Photo.LensModel"]],
  ["iso", ["ISO", "Exif.Photo.ISOSpeedRatings", "EXIF:ISO"]],
  ["aperture", ["Aperture", "FNumber", "EXIF:FNumber", "Exif.Photo.FNumber"]],
  ["shutter", ["ShutterSpeed", "ExposureTime", "EXIF:ExposureTime", "Exif.Photo.ExposureTime"]],
  ["focalLength", ["FocalLength", "EXIF:FocalLength", "Exif.Photo.FocalLength"]],
  ["captured", ["DateTimeOriginal", "CreateDate", "EXIF:DateTimeOriginal", "Exif.Photo.DateTimeOriginal"]],
];

function exifValue(exif: Record<string, unknown>, keys: string[]): string | undefined {
  for (const key of keys) {
    const value = exif[key];
    if (value === null || value === undefined || value === "") continue;
    if (Array.isArray(value)) return value.join(", ");
    if (typeof value === "string") return value;
    if (typeof value === "number" || typeof value === "boolean") return String(value);
    return JSON.stringify(value) ?? "";
  }
  return undefined;
}

/** The capture facts present in the raw EXIF; absent ones are left out. */
export function filterExifRows(exif: Record<string, unknown> | null): AssetExifRow[] {
  if (!exif) return [];
  return FIELDS.flatMap(([key, keys]) => {
    const value = exifValue(exif, keys);
    return value ? [{ key, value }] : [];
  });
}

function exifLabel(key: ExifRowKey): string {
  switch (key) {
    case "camera":
      return t("studio.info.camera");
    case "lens":
      return t("studio.info.lens");
    case "iso":
      return t("studio.info.iso");
    case "aperture":
      return t("studio.info.aperture");
    case "shutter":
      return t("studio.info.shutter");
    case "focalLength":
      return t("studio.info.focalLength");
    case "captured":
      return t("studio.info.captured");
  }
}

/** web/'s formatBytes: the file size in B, KB, MB or GB. */
export function formatBytes(bytes: number | null | undefined): string | null {
  if (!bytes || bytes <= 0) return null;
  const units = ["B", "KB", "MB", "GB"];
  let value = bytes;
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit += 1;
  }
  return `${value.toFixed(value < 10 && unit > 0 ? 1 : 0)} ${units[unit]}`;
}

/** The asset's file facts and capture facts: a definition list in the docked panel. */
export function InfoPanel(props: { fileName: string | null; sizeText: string | null; dimensionsText: string | null; typeText: string | null; exifRows: AssetExifRow[] }) {
  return (
    <View class="gap-6">
      <View role="group" accessibilityLabel={t("studio.asset.file")} class="gap-2">
        <LabelText role="header" accessibilityLevel={3}>
          {t("studio.asset.file")}
        </LabelText>
        <DefinitionList
          items={[
            { label: t("studio.asset.name"), value: props.fileName ? <Text class="font-mono text-sm text-fg">{props.fileName}</Text> : null },
            { label: t("studio.asset.size"), value: props.sizeText },
            { label: t("studio.asset.dim"), value: props.dimensionsText ? <Text class="tabular-nums text-sm text-fg">{props.dimensionsText}</Text> : null },
            { label: t("studio.asset.type"), value: props.typeText },
          ]}
        />
      </View>
      <If when={props.exifRows.length > 0}>
        <View role="group" accessibilityLabel={t("studio.asset.exif")} class="gap-2">
          <LabelText role="header" accessibilityLevel={3}>
            {t("studio.asset.exif")}
          </LabelText>
          <DefinitionList items={props.exifRows.map((row) => ({ label: exifLabel(row.key), value: row.value }))} />
        </View>
      </If>
    </View>
  );
}
