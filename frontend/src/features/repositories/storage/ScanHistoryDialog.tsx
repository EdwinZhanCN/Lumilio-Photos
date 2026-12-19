// web/'s VerificationHistoryModal: scan history as a master and detail. The
// runs are a list (beside the detail from `sm` up, above it below), the
// selected run's facts a definition list; the newest is selected at first.
// The list reads `/verifications`; a selected run is read again for its
// latest facts.
import { computed, resource, Scroll, signal, Text, View, windowSize } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, Pressable, Skeleton } from "lumilio-ui";
import { motion } from "lumilio-ui/motion";
import { Dialog } from "lumilio-ui/overlays";
import { DefinitionList } from "../../../components/ledger";
import { effectiveLanguage } from "../../../lib/preferences";
import { getScan, listScans, type ScanRun } from "./api";
import { scanModeLabel, scanStatusLabel } from "./scanCopy";
import { formatDateTime } from "./time";

function RunDetail(props: { run: ScanRun }) {
  const number = (value: number | undefined) => new Intl.NumberFormat(effectiveLanguage()).format(value ?? 0);
  return (
    <DefinitionList
      labelWidth={120}
      items={[
        { label: t("storagePanel.verificationHistory.fieldStatus"), value: scanStatusLabel(props.run.status) },
        { label: t("storagePanel.verificationHistory.fieldMode"), value: scanModeLabel(props.run.mode) },
        { label: t("storagePanel.verificationHistory.fieldStarted"), value: props.run.started_at ? formatDateTime(props.run.started_at, effectiveLanguage()) : null },
        { label: t("storagePanel.verificationHistory.fieldFinished"), value: props.run.finished_at ? formatDateTime(props.run.finished_at, effectiveLanguage()) : null },
        { label: t("storagePanel.verificationHistory.fieldSeen"), value: number(props.run.seen) },
        { label: t("storagePanel.verificationHistory.fieldNew"), value: number(props.run.new_entries) },
        { label: t("storagePanel.verificationHistory.fieldChanged"), value: number(props.run.changed) },
        { label: t("storagePanel.verificationHistory.fieldErrors"), value: number(props.run.errors) },
        {
          label: t("storagePanel.verificationHistory.fieldOperation"),
          value: props.run.operation_id ? (
            <View selectable>
              <Text class="font-mono text-xs text-fg">{props.run.operation_id}</Text>
            </View>
          ) : null,
        },
      ]}
    />
  );
}

function SkeletonLines(props: { widths: number[]; height: number }) {
  return (
    <View accessibilityState={{ busy: true }} class="gap-2">
      {props.widths.map((width) => (
        <Skeleton width={width} height={props.height} />
      ))}
    </View>
  );
}

export function ScanHistoryDialog(props: { repositoryId: string; name: string; onClose: () => void }) {
  const selected = signal<string | undefined>(undefined);
  const runs = resource(async () => {
    const list = await listScans(props.repositoryId);
    if (selected() === undefined && list[0]?.operation_id) selected.set(list[0].operation_id);
    return list;
  });
  const detail = resource(
    () => selected() ?? null,
    async (id) => (await getScan(props.repositoryId, id).catch(() => null)) ?? null,
  );
  const shown = () => (detail() && detail()!.operation_id === selected() ? detail()! : runs()?.find((run) => run.operation_id === selected()));
  // web/'s `sm:` layout: side by side from a 640 px window up.
  const wide = computed(() => windowSize().width >= 640);
  const when = (run: ScanRun) => formatDateTime(run.started_at ?? run.created_at, effectiveLanguage());
  return (
    <Dialog
      open
      size="lg"
      title={t("storagePanel.verificationHistory.title")}
      description={props.name}
      onClose={props.onClose}
      footer={<Button label={t("common.close")} onPress={props.onClose} />}
    >
      <View class={`min-h-56 gap-4 ${wide() ? "flex-row" : ""}`}>
        <Scroll class={wide() ? "w-60 shrink-0" : "max-h-56 shrink-0"}>
          {runs.error() ? (
            <Alert tone="danger">{t("storagePanel.verificationHistory.loadFailed")}</Alert>
          ) : runs() === undefined ? (
            <SkeletonLines widths={[240, 240, 240]} height={36} />
          ) : runs()!.length === 0 ? (
            <Text class="text-sm text-fg-muted">{t("storagePanel.verificationHistory.empty")}</Text>
          ) : (
            <View web={{ element: "ul" }} accessibilityLabel={t("storagePanel.verificationHistory.title")} class="gap-0.5">
              <Each of={runs()!} key={(run) => run.operation_id ?? `${run.started_at ?? run.created_at}`}>
                {(run) => (
                  <View web={{ element: "li" }}>
                    <Pressable
                      label={`${scanStatusLabel(run().status) ?? "—"}, ${when(run())}`}
                      selected={run().operation_id === selected()}
                      onPress={() => selected.set(run().operation_id)}
                      class={`items-start rounded-md px-2.5 py-1.5 ${motion.colors} ${run().operation_id === selected() ? "bg-accent-soft" : "hover:bg-hover active:bg-active"}`}
                    >
                      <Text class={`text-sm font-medium ${run().operation_id === selected() ? "text-accent-text" : "text-fg"}`}>{scanStatusLabel(run().status) ?? "—"}</Text>
                      <Text class="tabular-nums text-xs text-fg-subtle">{when(run())}</Text>
                    </Pressable>
                  </View>
                )}
              </Each>
            </View>
          )}
        </Scroll>
        <View class="min-w-0 flex-1">
          {shown() ? (
            <RunDetail run={shown()!} />
          ) : detail.loading() ? (
            <SkeletonLines widths={[160, 224, 192]} height={16} />
          ) : (
            <Text class="text-sm text-fg-muted">{t("storagePanel.verificationHistory.selectRun")}</Text>
          )}
        </View>
      </View>
    </Dialog>
  );
}
