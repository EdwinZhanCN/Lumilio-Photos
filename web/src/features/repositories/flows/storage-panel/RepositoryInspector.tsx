import { useMemo } from "react";
import { DefinitionList, type DefinitionListItem } from "@/components/ledger";
import { Dialog, Skeleton } from "@lumilio/ui";
import { trashLabel } from "@/lib/assets/lifecycleCopy";
import { useI18n } from "@/lib/i18n";
import {
  localizeStorageActionAlternatives,
  localizeStorageActionBlockers,
} from "@/lib/http-commons/problem";
import { formatBytes } from "@/lib/utils/formatters";
import { useStorageDiagnostics } from "../../api/useStorageDiagnostics";
import { storageActionLabel } from "../../model/storageActionCopy";
import { storageStateLabel, verificationLabel } from "./storageStateCopy";
import type { RepositoryRow } from "./storageViewModel";

type Props = {
  repository: RepositoryRow;
  /** Display name resolved by the caller, so product terms stay in one place. */
  displayName: string;
};

const mono = (value: string) => <span className="font-mono text-mono">{value}</span>;
const count = (value: number | undefined) => (value ? value.toLocaleString() : null);

/**
 * The facts of one Repository as a definition list: where it is measured, what
 * state it is in, what the Server will not let you do and why, and the
 * technical identity an operator may need to copy. Capacity is one sentence
 * that names its storage once.
 */
export default function RepositoryInspector({ repository, displayName }: Props) {
  const { t } = useI18n();
  const diagnostics = useStorageDiagnostics(true);

  const diagnostic = useMemo(
    () =>
      (diagnostics.data?.items ?? []).find(
        (item) => item.entityType === "repository" && item.target_id === repository.id,
      ),
    [diagnostics.data?.items, repository.id],
  );

  const storageName =
    repository.storage.kind === "named"
      ? repository.storage.name
      : repository.storage.kind === "system"
        ? t("storagePanel.storage.system", "Built-in storage")
        : t("storagePanel.storage.unknown", "Storage not resolved");

  const items: DefinitionListItem[] = [
    { label: t("storagePanel.inspector.storage", "Storage"), value: storageName },
    {
      label: t("storagePanel.inspector.filesystem", "Filesystem"),
      value: repository.filesystem || null,
    },
    {
      label: t("storagePanel.inspector.available", "Capacity"),
      value: repository.capacity?.capacityKnown
        ? t("storagePanel.capacityValue", "{{available}} available of {{total}}", {
            available: formatBytes(repository.capacity.availableBytes ?? 0),
            total: formatBytes(repository.capacity.totalBytes ?? 0),
          })
        : null,
    },
    {
      label: t("storagePanel.inspector.state", "State"),
      value: storageStateLabel(t, repository.state),
    },
    {
      label: t("storagePanel.inspector.assets", "Assets"),
      value: repository.assetCount.toLocaleString(),
    },
    {
      label: t("storagePanel.inspector.verification", "Scan"),
      value: verificationLabel(t, repository.verification),
    },
  ];

  // Zero is quiet: Trash and recovery facts appear only when there is something to say.
  const quiet: DefinitionListItem[] = [
    { label: trashLabel(t), value: count(repository.trashCount) },
    {
      label: t("storagePanel.inspector.trashSize", "Trash size"),
      value: repository.trashBytes ? formatBytes(repository.trashBytes) : null,
    },
    {
      label: t("storagePanel.inspector.trashHeld", "Held in Trash"),
      value: count(repository.trashHeldCount),
    },
    {
      label: t("storagePanel.inspector.recovery", "Recovery"),
      value: repository.recoveryItemCount
        ? t("storagePanel.inspector.recoveryItems", "{{count}} files await a decision", {
            count: repository.recoveryItemCount,
          })
        : null,
    },
  ];
  items.push(...quiet.filter((item) => item.value !== null));

  // Withheld actions are explained with the Server's own blockers and the
  // legal alternatives, the same copy the refused command would show.
  for (const block of repository.unavailableActions) {
    items.push({
      label: t("storagePanel.inspector.withheld", "{{action}} withheld", {
        action: storageActionLabel(block.action, t),
      }),
      value:
        [
          localizeStorageActionBlockers(block.blockers, t),
          localizeStorageActionAlternatives(block.alternatives, t),
        ]
          .filter(Boolean)
          .join(" ") || null,
    });
  }

  if (repository.storage.kind !== "unknown" && repository.storage.mountPath) {
    items.push({
      label: t("storagePanel.inspector.mountPath", "Mount point"),
      value: mono(repository.storage.mountPath),
    });
  }

  if (diagnostic) {
    items.push(
      {
        label: t("storagePanel.technical.mount", "Mount"),
        value:
          diagnostic.mount_id || diagnostic.device
            ? mono(diagnostic.mount_id || diagnostic.device || "")
            : null,
      },
      {
        label: t("storagePanel.technical.effectiveIdentity", "Effective identity"),
        value:
          diagnostic.effective_uid || diagnostic.effective_gid
            ? mono(`${diagnostic.effective_uid || "0"}:${diagnostic.effective_gid || "0"}`)
            : null,
      },
      {
        label: t("storagePanel.technical.caseBehavior", "Case behavior"),
        value: diagnostic.case_behavior_known
          ? diagnostic.case_sensitive
            ? t("storagePanel.technical.caseSensitive", "Case-sensitive")
            : t("storagePanel.technical.caseInsensitive", "Case-insensitive")
          : null,
      },
      {
        label: t("storagePanel.technical.marker", "Marker identity"),
        value: diagnostic.marker_uuid ? mono(diagnostic.marker_uuid) : null,
      },
      {
        label: t("storagePanel.technical.lockHolder", "Lock holder"),
        value: diagnostic.lock_holder ? mono(diagnostic.lock_holder) : null,
      },
    );
  }

  return (
    <div role="group" aria-label={displayName}>
      <DefinitionList items={items} labelWidth={144} />
    </div>
  );
}

/** The Details command's dialog: one Repository's facts, read-only. */
export function RepositoryDetailsDialog({
  repository,
  displayName,
  onClose,
}: {
  repository: RepositoryRow | null;
  displayName: string;
  onClose: () => void;
}) {
  const { t } = useI18n();
  return (
    <Dialog
      open={repository !== null}
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={displayName}
      description={t(
        "storagePanel.details.description",
        "Where this Repository is measured and what the Server allows for it.",
      )}
      cancelLabel={t("common.close", "Close")}
    >
      {repository ? (
        <RepositoryInspector repository={repository} displayName={displayName} />
      ) : (
        <Skeleton className="h-24 w-full" />
      )}
    </Dialog>
  );
}
