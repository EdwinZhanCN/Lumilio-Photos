import { useState } from "react";
import { DefinitionList } from "@/components/ledger";
import { Alert, Dialog } from "@lumilio/ui";
import { useMessage } from "@/features/notifications";
import { useI18n } from "@/lib/i18n";
import { localizeAPIProblem } from "@/lib/http-commons/problem";
import { useRemoveStorageLocation } from "../../api/useRemoveStorageLocation";
import { getStorageEntityDisplayName } from "../../model/storageEntities";
import type { StorageLocationOption } from "../../types";

/** The facts of a Storage Location the removal dialog names and acts on. */
export type RemovableStorageLocation = Pick<
  StorageLocationOption,
  "id" | "entityType" | "kind" | "rawName" | "path" | "repository_count" | "can_remove"
>;

/**
 * Removing a Storage Location is an irreversible change to its registration,
 * so it names the Location and what stays on disk, and its danger button is
 * labelled with the verb and the object.
 */
export default function RemoveStorageLocationModal({
  root,
  isOpen,
  onClose,
}: {
  root: RemovableStorageLocation | null;
  isOpen: boolean;
  onClose: () => void;
}) {
  const { t } = useI18n();
  const showMessage = useMessage();
  const removeStorageLocation = useRemoveStorageLocation();
  const [failure, setFailure] = useState<string | null>(null);

  if (!root || !root.id) return null;
  const displayName = getStorageEntityDisplayName(root, t);

  const handleRemove = async () => {
    if (!root.id || !root.can_remove || removeStorageLocation.isPending) return;
    setFailure(null);
    try {
      await removeStorageLocation.mutateAsync({ params: { path: { id: root.id } } });
      showMessage(
        "success",
        t("manage.repositories.storageLocationRemoved", "Storage Location removed from Lumilio."),
      );
      onClose();
    } catch (reason: unknown) {
      setFailure(
        localizeAPIProblem(
          reason,
          t,
          t(
            "manage.repositories.storageLocationRemoveFailed",
            "Storage Location could not be removed.",
          ),
        ),
      );
    }
  };

  return (
    <Dialog
      open={isOpen}
      onOpenChange={(open) => {
        if (!open) {
          setFailure(null);
          onClose();
        }
      }}
      role="alertdialog"
      size="sm"
      title={t(
        "manage.repositories.storageLocationRemoveTitle",
        "Remove the Storage Location {{name}}?",
        { name: displayName },
      )}
      description={t(
        "manage.repositories.storageLocationRemoveConfirmation",
        "Its folder, .lumilioroot marker, and every file on disk will be preserved.",
      )}
      primaryAction={{
        label: t("manage.repositories.storageLocationRemove", "Remove {{name}}", {
          name: displayName,
        }),
        variant: "danger",
        onClick: () => void handleRemove(),
        pending: removeStorageLocation.isPending,
        disabled: !root.can_remove,
      }}
      error={failure ? <Alert tone="danger">{failure}</Alert> : undefined}
    >
      {/* A Storage Location owns registration, never capacity: the figure
          belongs to the Repositories measured on it. */}
      <DefinitionList
        items={[
          {
            label: t("manage.repositories.storageLocationFolder", "Folder"),
            value: root.path ? (
              <span className="font-mono text-mono break-all">{root.path}</span>
            ) : null,
          },
          {
            label: t("manage.repositories.storageLocationRepositories", "Repositories"),
            value: (root.repository_count ?? 0).toLocaleString(),
          },
        ]}
      />
    </Dialog>
  );
}
