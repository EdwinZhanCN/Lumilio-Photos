import { useEffect, useState } from "react";
import { Alert, ConfirmDialog, Dialog } from "@lumilio/ui";
import { useMessage } from "@/features/notifications";
import { localizeAPIProblem } from "@/lib/http-commons/problem";
import { useI18n } from "@/lib/i18n.tsx";
import { useMergePeople } from "../../api/usePeople";
import PersonPicker from "./PersonPicker";

type PersonMergeDialogProps = {
  open: boolean;
  personId: number;
  /** The destination person's display name. */
  name: string;
  onClose: () => void;
};

/** Choose people who are really this person, then confirm the merge. */
export default function PersonMergeDialog({
  open,
  personId,
  name,
  onClose,
}: PersonMergeDialogProps) {
  const { t } = useI18n();
  const showMessage = useMessage();
  const { mergePeople, isMerging } = useMergePeople();
  const [sourceIds, setSourceIds] = useState<number[]>([]);
  const [confirming, setConfirming] = useState(false);
  const [failure, setFailure] = useState<string | null>(null);

  useEffect(() => {
    if (!open) return;
    setSourceIds([]);
    setConfirming(false);
    setFailure(null);
  }, [open]);

  const merge = async () => {
    setFailure(null);
    try {
      await mergePeople(personId, sourceIds);
      showMessage("success", t("people.merge.success", "People merged"));
      setConfirming(false);
      onClose();
    } catch (error) {
      setConfirming(false);
      setFailure(
        localizeAPIProblem(error, t, t("people.merge.error", "The people could not be merged.")),
      );
    }
  };

  return (
    <>
      <Dialog
        open={open}
        onOpenChange={(next) => !next && onClose()}
        title={t("people.merge.title", "Merge people")}
        description={t(
          "people.merge.description",
          "The selected people will be merged into {{name}}. Their assets stay in their Repositories and people filters may change.",
          { name },
        )}
        dismissible={!isMerging}
        error={failure ? <Alert tone="danger">{failure}</Alert> : undefined}
        primaryAction={{
          label: t("people.merge.review", "Review merge"),
          onClick: () => setConfirming(true),
          disabled: sourceIds.length === 0,
        }}
        cancelLabel={t("common.cancel", "Cancel")}
      >
        <PersonPicker
          excludeIds={[personId]}
          selectedIds={sourceIds}
          onChange={setSourceIds}
          multiSelect
        />
      </Dialog>
      <ConfirmDialog
        open={open && confirming}
        onOpenChange={setConfirming}
        tone="danger"
        title={t("people.merge.confirmTitle", "Merge {{count}} people into {{name}}?", {
          count: sourceIds.length,
          name,
        })}
        description={t(
          "people.merge.confirmDescription",
          "Their faces become this person's. The corrections are kept when people are rebuilt.",
        )}
        confirmLabel={t("people.merge.confirm", "Merge")}
        pending={isMerging}
        onConfirm={() => void merge()}
      />
    </>
  );
}
