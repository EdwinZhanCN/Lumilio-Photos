import { useMemo } from "react";
import { useI18n } from "@/lib/i18n.tsx";
import type { TraceCopy } from "../../model/trace";
import { useConfirmationMessage } from "./blocks/confirmationCopy";

/** The localized words both agent surfaces put on a run's steps. */
export function useTraceCopy(): TraceCopy {
  const { t } = useI18n();
  const messageFor = useConfirmationMessage();
  return useMemo(
    () => ({
      toolRunning: t("lumilio.tools.running", "Working on it."),
      toolDone: t("lumilio.tools.done", "Done."),
      toolFailed: t("lumilio.tools.failed", "This step failed."),
      toolCancelled: t("lumilio.tools.cancelled", "Stopped"),
      emptyResult: t("lumilio.tools.emptyResult", "No matching assets"),
      answer: t("lumilio.island.answer", "Answer"),
      note: t("lumilio.island.note", "Note"),
      confirmLabel: t("lumilio.chat.confirmation.confirm", "Confirm"),
      approvalMessage: (block) => messageFor(block) || t("lumilio.chat.confirmation.title"),
      failed: t("lumilio.chat.connectionFailed", "The assistant could not complete this request."),
    }),
    [t, messageFor],
  );
}
