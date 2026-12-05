import { useEffect, useState } from "react";
import { Alert, Dialog } from "@lumilio/ui";
import { useMessage } from "@/features/notifications";
import { useI18n } from "@/lib/i18n";
import { localizeAPIProblem } from "@/lib/http-commons/problem";
import EventPicker from "./EventPicker";

type EventMoveModalProps = {
  open: boolean;
  currentEventId: string;
  selectedCount: number;
  isMoving: boolean;
  onClose: () => void;
  onMove: (targetEventId: string) => Promise<unknown>;
};

/** Destination picker and confirmation for moving selected logical media. */
export default function EventMoveModal({
  open,
  currentEventId,
  selectedCount,
  isMoving,
  onClose,
  onMove,
}: EventMoveModalProps) {
  const { t } = useI18n();
  const showMessage = useMessage();
  const [selectedIds, setSelectedIds] = useState<string[]>([]);
  const [failure, setFailure] = useState<string | null>(null);

  useEffect(() => {
    if (open) {
      setSelectedIds([]);
      setFailure(null);
    }
  }, [open]);

  const handleMove = async () => {
    const targetId = selectedIds[0];
    if (!targetId || isMoving) return;
    setFailure(null);
    try {
      await onMove(targetId);
      showMessage(
        "success",
        t("events.moveSuccess", "Moved {{count}} assets to the selected Event", {
          count: selectedCount,
        }),
      );
      onClose();
    } catch (error) {
      setFailure(
        localizeAPIProblem(error, t, t("events.moveError", "The assets could not be moved.")),
      );
    }
  };

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => !next && onClose()}
      title={t("events.moveTitle", "Move to another Event")}
      description={t(
        "events.moveDescription",
        "Choose the destination for {{count}} selected assets. The files remain in their Repositories.",
        { count: selectedCount },
      )}
      dismissible={!isMoving}
      error={failure ? <Alert tone="danger">{failure}</Alert> : undefined}
      primaryAction={{
        label: t("events.moveConfirm", "Move assets"),
        onClick: () => void handleMove(),
        pending: isMoving,
        disabled: selectedIds.length !== 1,
      }}
      cancelLabel={t("common.cancel", "Cancel")}
    >
      <EventPicker
        excludeIds={[currentEventId]}
        selectedIds={selectedIds}
        onChange={setSelectedIds}
      />
    </Dialog>
  );
}
