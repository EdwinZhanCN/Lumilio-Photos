import { useEffect, useState } from "react";
import { Alert, ConfirmDialog, Dialog } from "@lumilio/ui";
import { useMessage } from "@/features/notifications";
import { useI18n } from "@/lib/i18n";
import { localizeAPIProblem } from "@/lib/http-commons/problem";
import EventPicker from "./EventPicker";

type EventMergeDialogProps = {
  open: boolean;
  eventId: string;
  /** The destination Event's title. */
  title: string;
  isMerging: boolean;
  onClose: () => void;
  onMerge: (eventIds: string[]) => Promise<unknown>;
};

/** Choose Events to fold into this one, then confirm: old links redirect here. */
export default function EventMergeDialog({
  open,
  eventId,
  title,
  isMerging,
  onClose,
  onMerge,
}: EventMergeDialogProps) {
  const { t } = useI18n();
  const showMessage = useMessage();
  const [mergeIds, setMergeIds] = useState<string[]>([]);
  const [confirming, setConfirming] = useState(false);
  const [failure, setFailure] = useState<string | null>(null);

  useEffect(() => {
    if (!open) return;
    setMergeIds([]);
    setConfirming(false);
    setFailure(null);
  }, [open]);

  const merge = async () => {
    setFailure(null);
    try {
      await onMerge(mergeIds);
      showMessage(
        "success",
        t("events.mergeSuccess", "Merged {{count}} Events", { count: mergeIds.length + 1 }),
      );
      setConfirming(false);
      onClose();
    } catch (error) {
      setConfirming(false);
      setFailure(
        localizeAPIProblem(error, t, t("events.mergeError", "The Events could not be merged.")),
      );
    }
  };

  return (
    <>
      <Dialog
        open={open}
        onOpenChange={(next) => !next && onClose()}
        title={t("events.mergeTitle", "Merge Events")}
        description={t(
          "events.mergeDescription",
          "Selected Events will be merged into {{name}}. Assets stay in their Repositories and this Event remains the destination.",
          { name: title },
        )}
        dismissible={!isMerging}
        error={failure ? <Alert tone="danger">{failure}</Alert> : undefined}
        primaryAction={{
          label: t("events.mergeReview", "Review merge"),
          onClick: () => setConfirming(true),
          disabled: mergeIds.length === 0,
        }}
        cancelLabel={t("common.cancel", "Cancel")}
      >
        <EventPicker
          excludeIds={[eventId]}
          selectedIds={mergeIds}
          onChange={setMergeIds}
          multiSelect
        />
      </Dialog>
      <ConfirmDialog
        open={open && confirming}
        onOpenChange={setConfirming}
        tone="danger"
        title={t("events.mergeConfirmTitle", "Merge {{count}} Events into {{name}}?", {
          count: mergeIds.length,
          name: title,
        })}
        description={t(
          "events.mergeConfirmMessage",
          "This will move the selected Events into the current Event and redirect their old links.",
        )}
        confirmLabel={t("events.mergeConfirm", "Merge Events")}
        pending={isMerging}
        onConfirm={() => void merge()}
      />
    </>
  );
}
