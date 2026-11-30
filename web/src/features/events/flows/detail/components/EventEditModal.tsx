import { useEffect, useState, type FormEvent } from "react";
import { Alert, Dialog, Field, Input, Switch } from "@lumilio/ui";
import { useMessage } from "@/features/notifications";
import { useI18n } from "@/lib/i18n";
import { localizeAPIProblem } from "@/lib/http-commons/problem";
import type { EventDetail, EventPatch } from "../../../model/event";

type EventEditModalProps = {
  open: boolean;
  event: EventDetail;
  /** The title the system would give: shown as the name field's placeholder. */
  automaticTitle: string;
  isSaving: boolean;
  onClose: () => void;
  onSave: (patch: EventPatch) => Promise<unknown>;
};

const FORM_ID = "event-edit-form";

/** Name and visibility of one owner-scoped Event. */
export default function EventEditModal({
  open,
  event,
  automaticTitle,
  isSaving,
  onClose,
  onSave,
}: EventEditModalProps) {
  const { t } = useI18n();
  const showMessage = useMessage();
  const [name, setName] = useState(event.title_override ?? "");
  const [isHidden, setIsHidden] = useState(Boolean(event.is_hidden));
  const [failure, setFailure] = useState<string | null>(null);

  useEffect(() => {
    if (!open) return;
    setName(event.title_override ?? "");
    setIsHidden(Boolean(event.is_hidden));
    setFailure(null);
  }, [event.event_id, event.is_hidden, event.title_override, open]);

  const trimmedName = name.trim();
  const nameChanged = trimmedName !== (event.title_override ?? "");
  const hiddenChanged = isHidden !== Boolean(event.is_hidden);

  const handleSave = async (formEvent: FormEvent) => {
    formEvent.preventDefault();
    if (!(nameChanged || hiddenChanged) || isSaving) return;
    const patch: EventPatch = {};
    if (nameChanged) {
      if (trimmedName) patch.title_override = trimmedName;
      else patch.clear_title_override = true;
    }
    if (hiddenChanged) patch.is_hidden = isHidden;
    setFailure(null);
    try {
      await onSave(patch);
      showMessage("success", t("events.edit.success", "Event updated"));
      onClose();
    } catch (error) {
      setFailure(
        localizeAPIProblem(error, t, t("events.edit.error", "The Event could not be updated.")),
      );
    }
  };

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => !next && onClose()}
      title={t("events.edit.title", "Edit Event")}
      dismissible={!isSaving}
      error={failure ? <Alert tone="danger">{failure}</Alert> : undefined}
      primaryAction={{
        label: t("common.save", "Save"),
        form: FORM_ID,
        type: "submit",
        pending: isSaving,
        disabled: !(nameChanged || hiddenChanged),
      }}
      cancelLabel={t("common.cancel", "Cancel")}
    >
      <form
        id={FORM_ID}
        onSubmit={(formEvent) => void handleSave(formEvent)}
        className="flex flex-col gap-4"
      >
        <Field
          label={t("events.edit.nameLabel", "Name")}
          hint={t("events.edit.nameHint", "Leave the name empty to title the Event by its dates.")}
        >
          <Input
            value={name}
            placeholder={automaticTitle}
            onChange={(formEvent) => setName(formEvent.target.value)}
          />
        </Field>
        <Switch
          checked={isHidden}
          onCheckedChange={setIsHidden}
          label={t("events.edit.hiddenLabel", "Hidden")}
          description={t(
            "events.edit.hiddenHint",
            "Hide this Event from Event lists without changing its assets or corrections.",
          )}
        />
      </form>
    </Dialog>
  );
}
