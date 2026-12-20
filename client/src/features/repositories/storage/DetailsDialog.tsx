// web/'s RepositoryInspector and RepositoryDetailsDialog: one Repository's
// facts, read-only. Where it is measured, its state, what the Server will not
// let you do and why (the refused command's own copy), and the technical
// identity an operator may copy (`/storage/diagnostics`), as web/'s
// definition list. Zero is quiet: Trash and recovery facts show only when
// there is something to say; any other fact the Server did not give is a dash.
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Button } from "lumilio-ui";
import { Dialog } from "lumilio-ui/overlays";
import { DefinitionList, type DefinitionListItem } from "../../../components/ledger";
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

const mono = (value: string) => (
  <View selectable>
    <Text class="font-mono text-xs text-fg">{value}</Text>
  </View>
);

/**
 * The definition list's items, in web/'s order. A fact the Server did not
 * give is a dash; only the quiet zeros (Trash, recovery) are left out.
 */
export function inspectorItems(row: RepositoryRow, diagnostic: Diagnostic | undefined, language: string): DefinitionListItem[] {
  const number = (value: number) => new Intl.NumberFormat(language).format(value);
  const count = (value: number | undefined) => (value ? number(value) : null);
  const storageName = row.storage.kind === "named" ? row.storage.name : row.storage.kind === "system" ? t("storagePanel.storage.system") : t("storagePanel.storage.unknown");
  const items: DefinitionListItem[] = [
    { label: t("storagePanel.inspector.storage"), value: storageName },
    { label: t("storagePanel.inspector.filesystem"), value: row.filesystem || null },
    {
      label: t("storagePanel.inspector.available"),
      value: row.capacity?.capacityKnown ? t("storagePanel.capacityValue", { available: formatBytes(row.capacity.availableBytes ?? 0), total: formatBytes(row.capacity.totalBytes ?? 0) }) : null,
    },
    { label: t("storagePanel.inspector.state"), value: storageStateLabel(row.state) },
    { label: t("storagePanel.inspector.assets"), value: number(row.assetCount) },
    { label: t("storagePanel.inspector.verification"), value: verificationLabel(row.verification) },
  ];
  // Zero is quiet: Trash and recovery facts appear only when there is something to say.
  const quiet: DefinitionListItem[] = [
    { label: t("assets.trash.title"), value: count(row.trashCount) },
    { label: t("storagePanel.inspector.trashSize"), value: row.trashBytes ? formatBytes(row.trashBytes) : null },
    { label: t("storagePanel.inspector.trashHeld"), value: count(row.trashHeldCount) },
    { label: t("storagePanel.inspector.recovery"), value: row.recoveryItemCount ? tn("storagePanel.inspector.recoveryItems", row.recoveryItemCount) : null },
  ];
  items.push(...quiet.filter((item) => item.value !== null));
  // Withheld actions are explained with the Server's own blockers and alternatives.
  for (const block of row.unavailableActions) {
    items.push({
      label: t("storagePanel.inspector.withheld", { action: storageActionLabel(block.action) }),
      value: [localizeStorageActionBlockers(block.blockers), localizeStorageActionAlternatives(block.alternatives)].filter(Boolean).join(" ") || null,
    });
  }
  if (row.storage.kind !== "unknown" && row.storage.mountPath) items.push({ label: t("storagePanel.inspector.mountPath"), value: mono(row.storage.mountPath) });
  if (diagnostic) {
    items.push(
      { label: t("storagePanel.technical.mount"), value: diagnostic.mount_id || diagnostic.device ? mono(diagnostic.mount_id || diagnostic.device || "") : null },
      {
        label: t("storagePanel.technical.effectiveIdentity"),
        value: diagnostic.effective_uid || diagnostic.effective_gid ? mono(`${diagnostic.effective_uid || "0"}:${diagnostic.effective_gid || "0"}`) : null,
      },
      {
        label: t("storagePanel.technical.caseBehavior"),
        value: diagnostic.case_behavior_known ? (diagnostic.case_sensitive ? t("storagePanel.technical.caseSensitive") : t("storagePanel.technical.caseInsensitive")) : null,
      },
      { label: t("storagePanel.technical.marker"), value: diagnostic.marker_uuid ? mono(diagnostic.marker_uuid) : null },
      { label: t("storagePanel.technical.lockHolder"), value: diagnostic.lock_holder ? mono(diagnostic.lock_holder) : null },
    );
  }
  return items;
}

export function DetailsDialog(props: { row: RepositoryRow; displayName: string; onClose: () => void }) {
  const diagnostic = signal<Diagnostic | undefined>(undefined);
  void api.GET("/api/v1/storage/diagnostics" as never, {} as never).then(
    ({ data }: { data?: unknown }) =>
      diagnostic.set(((data as { items?: Diagnostic[] } | undefined)?.items ?? []).find((item) => item.target_type === "repository" && item.target_id === props.row.id)),
    () => null,
  );
  return (
    <Dialog open title={props.displayName} description={t("storagePanel.details.description")} onClose={props.onClose} footer={<Button label={t("common.close")} onPress={props.onClose} />}>
      <View role="group" accessibilityLabel={props.displayName}>
        <DefinitionList labelWidth={144} items={inspectorItems(props.row, diagnostic(), effectiveLanguage())} />
      </View>
    </Dialog>
  );
}
