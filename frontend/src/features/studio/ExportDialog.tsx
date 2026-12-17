// web/'s StudioExportDialog (the shared PhotoExportDialog with Studio's
// formats and wording): format, quality (not for PNG, its percent under the
// track), size (the maximum, a percent, or a long edge) and file name, with
// the estimated output size and the file name shown as they change. No byte
// estimate: the file is encoded only on export. While it runs the controls
// are locked and the dialog cannot be dismissed; a failure shows inside it
// and the settings are kept. A JPEG or WebP carries the original's EXIF (the
// host worker); the note says so, as web/'s does. A PNG carries none.
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Button, Field } from "lumilio-ui";
import { Select, Slider } from "lumilio-ui/controls";
import { Dialog } from "lumilio-ui/overlays";
import { DefinitionList } from "../../components/ledger";
import { exportDimensions, photoExportFilename, type PhotoExportFormat, type PhotoExportSettings } from "../../lib/photoExport/model";
import { FieldLabel } from "./PanelParts";

const FORMATS: PhotoExportFormat[] = ["jpeg", "png", "webp"];

export function ExportDialog(props: {
  open: boolean;
  settings: () => PhotoExportSettings;
  onChange: (settings: PhotoExportSettings) => void;
  /** The composed output's pixel size: the crop, turned, with its frame. */
  width: number;
  height: number;
  onExport: () => Promise<void>;
  onClose: () => void;
}) {
  const busy = signal(false);
  const failure = signal("");
  const s = () => props.settings();
  const set = (patch: Partial<PhotoExportSettings>) => props.onChange({ ...s(), ...patch });
  const longEdge = () => Math.max(props.width, props.height, 1);
  const dimensions = () => exportDimensions(props.width, props.height, s().sizeMode);
  async function run() {
    if (busy()) return;
    busy.set(true);
    failure.set("");
    try {
      await props.onExport();
      props.onClose();
    } catch {
      failure.set(t("photoExport.failed"));
    } finally {
      busy.set(false);
    }
  }
  const number = (value: string) => (value.trim() !== "" && Number.isFinite(Number(value)) ? Number(value) : 1);
  return (
    <Dialog
      open={props.open}
      title={t("photoExport.title")}
      description={t("photoExport.studioSource")}
      closeLabel={t("common.close")}
      dismissible={!busy()}
      error={failure() || undefined}
      onClose={() => {
        if (busy()) return;
        failure.set("");
        props.onClose();
      }}
      footer={[
        <Button
          label={t("common.cancel")}
          disabled={busy()}
          onPress={() => {
            failure.set("");
            props.onClose();
          }}
        />,
        <Button variant="primary" label={busy() ? t("photoExport.exporting") : t("photoExport.confirm")} pending={busy()} onPress={() => void run()} />,
      ]}
    >
      <View class="gap-4" disabled={busy()}>
        <View class="gap-1.5">
          <FieldLabel>{t("photoExport.format")}</FieldLabel>
          <Select
            label={t("photoExport.format")}
            value={s().format}
            onChange={(value) => {
              const format = FORMATS.find((candidate) => candidate === value);
              if (format) set({ format });
            }}
            options={FORMATS.map((format) => ({ value: format, title: format.toUpperCase() }))}
          />
        </View>
        <If when={s().format !== "png"}>
          <View class="gap-1">
            <FieldLabel>{t("photoExport.quality")}</FieldLabel>
            <Slider label={t("photoExport.quality")} min={1} max={100} step={1} value={Math.round(s().quality * 100)} onChange={(value) => set({ quality: value / 100 })} />
            <Text class="tabular-nums text-xs text-fg-muted">{`${Math.round(s().quality * 100)}%`}</Text>
          </View>
        </If>
        <View class="gap-1.5">
          <FieldLabel>{t("photoExport.size")}</FieldLabel>
          <Select
            label={t("photoExport.size")}
            value={s().sizeMode.kind}
            onChange={(value) =>
              set({
                sizeMode:
                  value === "percent"
                    ? { kind: "percent", percent: 50 }
                    : value === "longEdge"
                      ? { kind: "longEdge", longEdge: dimensions() ? Math.min(2048, longEdge()) : 2048 }
                      : { kind: "original" },
              })
            }
            options={[
              { value: "original", title: t("photoExport.maximum") },
              { value: "percent", title: t("photoExport.percent"), disabled: !dimensions() },
              { value: "longEdge", title: t("photoExport.longEdge") },
            ]}
          />
        </View>
        <If when={s().sizeMode.kind === "percent"}>
          <Field
            label={t("photoExport.scale")}
            inputMode="numeric"
            value={String((s().sizeMode as { percent: number }).percent)}
            onChange={(value) => set({ sizeMode: { kind: "percent", percent: Math.min(100, Math.max(1, number(value))) } })}
          />
        </If>
        <If when={s().sizeMode.kind === "longEdge"}>
          <Field
            label={t("photoExport.longEdgePx")}
            inputMode="numeric"
            value={String((s().sizeMode as { longEdge: number }).longEdge)}
            onChange={(value) => set({ sizeMode: { kind: "longEdge", longEdge: Math.min(dimensions() ? longEdge() : 60000, Math.max(1, number(value))) } })}
          />
        </If>
        <Field label={t("photoExport.filename")} value={s().filename} onChange={(value) => set({ filename: value })} />
      </View>
      <View accessibilityLiveRegion="polite" class="mt-1 gap-2">
        <DefinitionList
          labelWidth={128}
          items={[
            { label: t("photoExport.output"), value: dimensions() ? `${dimensions()!.width} × ${dimensions()!.height}` : t("photoExport.sourceSize") },
            { label: t("photoExport.filename"), value: <Text class="font-mono text-sm text-fg">{photoExportFilename(s())}</Text> },
          ]}
        />
        <Text class="text-xs text-fg-subtle">{s().format === "png" ? t("photoExport.pngMetadata") : t("photoExport.studioMetadata")}</Text>
      </View>
    </Dialog>
  );
}
