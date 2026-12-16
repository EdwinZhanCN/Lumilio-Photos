// web/'s VerificationHistoryModal: the Repository's scans as a list, the
// selected one's facts beside it (the newest selected at first). The list
// reads `/verifications`; a selected run is read again for its latest facts.
import { effect, signal, Text, untracked, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, Spinner } from "lumilio-ui";
import { Dialog } from "lumilio-ui/overlays";
import { effectiveLanguage } from "../../../lib/preferences";
import { getScan, listScans, type ScanRun } from "./api";
import { scanModeLabel, scanStatusLabel } from "./scanCopy";
import { formatDateTime } from "./time";

function RunDetail(props: { run: ScanRun }) {
  const number = (value: number | undefined) => new Intl.NumberFormat(effectiveLanguage()).format(value ?? 0);
  const rows: [string, string | null][] = [
    [t("storagePanel.verificationHistory.fieldStatus"), scanStatusLabel(props.run.status)],
    [t("storagePanel.verificationHistory.fieldMode"), scanModeLabel(props.run.mode)],
    [t("storagePanel.verificationHistory.fieldStarted"), props.run.started_at ? formatDateTime(props.run.started_at, effectiveLanguage()) : null],
    [t("storagePanel.verificationHistory.fieldFinished"), props.run.finished_at ? formatDateTime(props.run.finished_at, effectiveLanguage()) : null],
    [t("storagePanel.verificationHistory.fieldSeen"), number(props.run.seen)],
    [t("storagePanel.verificationHistory.fieldNew"), number(props.run.new_entries)],
    [t("storagePanel.verificationHistory.fieldChanged"), number(props.run.changed)],
    [t("storagePanel.verificationHistory.fieldErrors"), number(props.run.errors)],
    [t("storagePanel.verificationHistory.fieldOperation"), props.run.operation_id ?? null],
  ];
  return (
    <View web={{ element: "ul" }} accessibilityLabel={t("storagePanel.verificationHistory.title")} class="gap-1">
      {rows.map(([label, value]) => (
        <View web={{ element: "li" }} class="flex-row gap-3">
          <Text class="w-30 text-xs text-fg-muted">{label}</Text>
          <Text class="flex-1 text-sm text-fg">{value ?? "—"}</Text>
        </View>
      ))}
    </View>
  );
}

export function ScanHistoryDialog(props: { repositoryId: string; name: string; onClose: () => void }) {
  const runs = signal<ScanRun[] | null>(null);
  const failed = signal(false);
  const selected = signal<string | undefined>(undefined);
  const detail = signal<ScanRun | null>(null);
  void listScans(props.repositoryId).then(
    (list) => {
      runs.set(list);
      selected.set(list[0]?.operation_id);
    },
    () => failed.set(true),
  );
  effect(() => {
    const id = selected();
    untracked(() => {
      detail.set(null);
      if (id) void getScan(props.repositoryId, id).then((run) => (selected() === id ? detail.set(run) : undefined), () => null);
    });
  });
  const shown = () => detail() ?? runs()?.find((run) => run.operation_id === selected());
  return (
    <Dialog open title={t("storagePanel.verificationHistory.title")} description={props.name} onClose={props.onClose} footer={<Button variant="ghost" label={t("common.close")} onPress={props.onClose} />}>
      {failed() ? (
        <Alert tone="danger">{t("storagePanel.verificationHistory.loadFailed")}</Alert>
      ) : runs() === null ? (
        <Spinner label={t("common.loading")} />
      ) : runs()!.length === 0 ? (
        <Text class="text-sm text-fg-muted">{t("storagePanel.verificationHistory.empty")}</Text>
      ) : (
        <View class="gap-3">
          <View web={{ element: "ul" }} accessibilityLabel={t("storagePanel.verificationHistory.title")} class="max-h-48 gap-0.5">
            {runs()!.map((run) => (
              <View web={{ element: "li" }}>
                <View
                  role="button"
                  accessibilityLabel={`${scanStatusLabel(run.status) ?? "—"}, ${formatDateTime(run.started_at ?? run.created_at, effectiveLanguage())}`}
                  accessibilityState={{ selected: run.operation_id === selected() }}
                  onPress={() => selected.set(run.operation_id)}
                  class={`rounded-md px-2.5 py-1.5 ${run.operation_id === selected() ? "bg-accent-soft" : ""}`}
                >
                  <Text class={`text-sm font-medium ${run.operation_id === selected() ? "text-accent-text" : "text-fg"}`}>{scanStatusLabel(run.status) ?? "—"}</Text>
                  <Text class="text-xs text-fg-subtle">{formatDateTime(run.started_at ?? run.created_at, effectiveLanguage())}</Text>
                </View>
              </View>
            ))}
          </View>
          {shown() ? <RunDetail run={shown()!} /> : <Text class="text-sm text-fg-muted">{t("storagePanel.verificationHistory.selectRun")}</Text>}
        </View>
      )}
    </Dialog>
  );
}
