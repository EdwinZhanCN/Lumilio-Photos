import { useEffect, useState } from "react";
import { Alert, Dialog } from "@lumilio/ui";
import { PhotoPicker } from "@/features/assets";
import { useMessage } from "@/features/notifications";
import { useI18n } from "@/lib/i18n";
import { localizeAPIProblem } from "@/lib/http-commons/problem";

type EventAddMediaModalProps = {
  open: boolean;
  eventId: string;
  isAdding: boolean;
  onClose: () => void;
  onAdd: (assetIds: string[]) => Promise<unknown>;
};

/** Multi-select asset picker for explicitly adding members to an Event. */
export default function EventAddMediaModal({
  open,
  eventId,
  isAdding,
  onClose,
  onAdd,
}: EventAddMediaModalProps) {
  const { t } = useI18n();
  const showMessage = useMessage();
  const [failure, setFailure] = useState<string | null>(null);

  useEffect(() => {
    if (open) setFailure(null);
  }, [open]);

  const handleAdd = async (assetIds: string[]) => {
    if (assetIds.length === 0) return;
    setFailure(null);
    try {
      await onAdd(assetIds);
      showMessage(
        "success",
        t("events.addMediaSuccess", "Added {{count}} assets to the Event", {
          count: assetIds.length,
        }),
      );
      onClose();
    } catch (error) {
      setFailure(
        localizeAPIProblem(error, t, t("events.addMediaError", "The assets could not be added.")),
      );
    }
  };

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => !next && onClose()}
      size="lg"
      title={t("events.addMedia", "Add assets")}
      dismissible={!isAdding}
      error={failure ? <Alert tone="danger">{failure}</Alert> : undefined}
      cancelLabel={t("common.close", "Close")}
    >
      <div className="h-[60vh]">
        <PhotoPicker
          scopeId={`event-add:${eventId}`}
          title={t("events.addMediaPickerTitle", "Choose assets")}
          selectionMode="multiple"
          typeFilter={null}
          confirmLabel={t("events.addSelectedMedia", "Add selected assets")}
          isConfirming={isAdding}
          onConfirm={handleAdd}
        />
      </div>
    </Dialog>
  );
}
