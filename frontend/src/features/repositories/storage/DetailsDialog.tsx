// web/'s RepositoryInspector and RepositoryDetailsDialog: one Repository's
// facts, read-only. Where it is measured, its state, what the Server will not
// let you do and why (the refused command's own copy), and the technical
// identity an operator may copy (`/storage/diagnostics`). Zero is quiet:
// Trash and recovery facts show only when there is something to say.
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Button } from "lumilio-ui";
import { Dialog } from "lumilio-ui/overlays";
import { formatBytes } from "../../../lib/format";
import { tn } from "../../../lib/i18n";
import { effectiveLanguage } from "../../../lib/preferences";
import { localizeStorageActionAlternatives, localizeStorageActionBlockers } from "../../../lib/problem";
import { api } from "../../../lib/session";
import { storageActionLabel, storageStateLabel, verificationLabel } from "./stateCopy";
import type { RepositoryRow } from "./viewModel";

type Diagnostic = {
  target_type?: string;
  target_id?: string;
  mount_id?: string;
  device?: string;
  effective_uid?: string;
  effective_gid?: string;
  case_behavior_known?: boolean;
  case_sensitive?: boolean;
  marker_uuid?: string;
  lock_holder?: string;
};

/** The definition list's rows; a null value is left out. Exported for its test. */
export function inspectorRows(row: RepositoryRow, diagnostic: Diagnostic | undefined, language: string): { label: string; value: string; mono?: boolean }[] {
  const number = (value: number) => new Intl.NumberFormat(language).format(value);
  const count = (value: number | undefined) => (value ? number(value) : null);
  const storageName = row.storage.kind === "named" ? row.storage.name : row.storage.kind === "system" ? t("storagePanel.storage.system") : t("storagePanel.storage.unknown");
  const items: { label: string; value: string | null; mono?: boolean }[] = [
    { label: t("storagePanel.inspector.storage"), value: storageName },
    { label: t("storagePanel.inspector.filesystem"), value: row.filesystem || null },
    {
      label: t("storagePanel.inspector.available"),
      value: row.capacity?.capacityKnown ? t("storagePanel.capacityValue", { available: formatBytes(row.capacity.availableBytes ?? 0), total: formatBytes(row.capacity.totalBytes ?? 0) }) : null,
    },
    { label: t("storagePanel.inspector.state"), value: storageStateLabel(row.state) },
    { label: t("storagePanel.inspector.assets"), value: number(row.assetCount) },
    { label: t("storagePanel.inspector.verification"), value: verificationLabel(row.verification) },
    { label: t("assets.trash.title"), value: count(row.trashCount) },
    { label: t("storagePanel.inspector.trashSize"), value: row.trashBytes ? formatBytes(row.trashBytes) : null },
    { label: t("storagePanel.inspector.trashHeld"), value: count(row.trashHeldCount) },
    { label: t("storagePanel.inspector.recovery"), value: row.recoveryItemCount ? tn("storagePanel.inspector.recoveryItems", row.recoveryItemCount) : null },
    ...row.unavailableActions.map((block) => ({
      label: t("storagePanel.inspector.withheld", { action: storageActionLabel(block.action) }),
      value: [localizeStorageActionBlockers(block.blockers), localizeStorageActionAlternatives(block.alternatives)].filter(Boolean).join(" ") || null,
    })),
    { label: t("storagePanel.inspector.mountPath"), value: row.storage.kind !== "unknown" && row.storage.mountPath ? row.storage.mountPath : null, mono: true },
  ];
  if (diagnostic) {
    items.push(
      { label: t("storagePanel.technical.mount"), value: diagnostic.mount_id || diagnostic.device || null, mono: true },
      { label: t("storagePanel.technical.effectiveIdentity"), value: diagnostic.effective_uid || diagnostic.effective_gid ? `${diagnostic.effective_uid || "0"}:${diagnostic.effective_gid || "0"}` : null, mono: true },
      { label: t("storagePanel.technical.caseBehavior"), value: diagnostic.case_behavior_known ? (diagnostic.case_sensitive ? t("storagePanel.technical.caseSensitive") : t("storagePanel.technical.caseInsensitive")) : null },
      { label: t("storagePanel.technical.marker"), value: diagnostic.marker_uuid || null, mono: true },
      { label: t("storagePanel.technical.lockHolder"), value: diagnostic.lock_holder || null, mono: true },
    );
  }
  return items.filter((item): item is { label: string; value: string; mono?: boolean } => item.value !== null);
}

export function DetailsDialog(props: { row: RepositoryRow; displayName: string; onClose: () => void }) {
  const diagnostic = signal<Diagnostic | undefined>(undefined);
  void api.GET("/api/v1/storage/diagnostics" as never, {} as never).then(
    ({ data }: { data?: unknown }) =>
      diagnostic.set(((data as { items?: Diagnostic[] } | undefined)?.items ?? []).find((item) => item.target_type === "repository" && item.target_id === props.row.id)),
    () => null,
  );
  return (
    <Dialog open title={props.displayName} description={t("storagePanel.details.description")} onClose={props.onClose} footer={<Button variant="ghost" label={t("common.close")} onPress={props.onClose} />}>
      <View role="group" accessibilityLabel={props.displayName}>
        <View web={{ element: "ul" }} accessibilityLabel={props.displayName} class="gap-1.5">
          {inspectorRows(props.row, diagnostic(), effectiveLanguage()).map((item) => (
            <View web={{ element: "li" }} class="flex-row gap-3">
              <Text class="w-36 text-xs text-fg-muted">{item.label}</Text>
              <Text class={`flex-1 text-sm text-fg ${item.mono ? "font-mono" : ""}`}>{item.value}</Text>
            </View>
          ))}
        </View>
      </View>
    </Dialog>
  );
}
