// web/'s PhotoExportDialog, shared by Studio (its edits, developed on the
// device) and the viewer (the Server's export of the original): format,
// quality (not for PNG, its percent under the track), size (the maximum, a
// percent, or a long edge) and file name, with the output size and the file
// name shown as they change. No byte estimate: the file is encoded only on
// export. While it runs the controls are locked and the dialog cannot be
// dismissed; a failure shows inside it and the settings are kept. The caller
// names its source and what becomes of the metadata.
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Button, Field } from "lumilio-ui";
import { Select, Slider } from "lumilio-ui/controls";
import { Dialog } from "lumilio-ui/overlays";
import { DefinitionList } from "../ledger";
import { exportDimensions, photoExportFilename, type PhotoExportFormat, type PhotoExportSettings } from "../../lib/photoExport/model";

function FieldLabel(props: { children: string }) {
  return (
    <Text accessibilityElementsHidden class="text-xs font-medium text-fg-muted">
      {props.children}
    </Text>
  );
}

const STUDIO_FORMATS: PhotoExportFormat[] = ["jpeg", "png", "webp"];

export function ExportDialog(props: {
  open: boolean;
  /** What is exported (web/'s sourceLabel). */
  description: string;
  /** What becomes of the metadata in this format (web/'s metadataNote). */
  note: (format: PhotoExportFormat) => string;
  /** The formats offered; Studio's three by default. */
  formats?: PhotoExportFormat[];
  settings: () => PhotoExportSettings;
  onChange: (settings: PhotoExportSettings) => void;
  /** The composed output's pixel size: the crop, turned, with its frame. */
  width: number;
  height: number;
  /** Resolves with whether it exported; the dialog stays when the user chose no place. */
  onExport: () => Promise<boolean>;
  onClose: () => void;
}) {
  const busy = signal(false);
  const failure = signal("");
  const formats = () => props.formats ?? STUDIO_FORMATS;
  const s = () => props.settings();
  const set = (patch: Partial<PhotoExportSettings>) => props.onChange({ ...s(), ...patch });
  const longEdge = () => Math.max(props.width, props.height, 1);
  const dimensions = () => exportDimensions(props.width, props.height, s().sizeMode);
  async function run() {
    if (busy()) return;
    busy.set(true);
    failure.set("");
    try {
      if (await props.onExport()) props.onClose();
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
      description={props.description}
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
              const format = formats().find((candidate) => candidate === value);
              if (format) set({ format });
            }}
            options={formats().map((format) => ({ value: format, title: format.toUpperCase() }))}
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
          label={t("photoExport.output")}
          labelWidth={128}
          items={[
            { label: t("photoExport.output"), value: dimensions() ? `${dimensions()!.width} × ${dimensions()!.height}` : t("photoExport.sourceSize") },
            { label: t("photoExport.filename"), value: <Text class="font-mono text-sm text-fg">{photoExportFilename(s())}</Text> },
          ]}
        />
        <Text class="text-xs text-fg-subtle">{props.note(s().format)}</Text>
      </View>
    </Dialog>
  );
}
