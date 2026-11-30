import { useRef, useState } from "react";
import { useI18n } from "@/lib/i18n";

/**
 * Runs one music action at a time. `status` lets a dialog show the failure
 * inside itself; `feedback` is the quiet sentence for a page.
 */
export function useMusicFeedback() {
  const { t } = useI18n();
  const busy = useRef(false);
  const [status, setStatus] = useState<"idle" | "pending" | "success" | "error">("idle");
  const run = async (action: () => Promise<unknown>) => {
    if (busy.current) return;
    busy.current = true;
    setStatus("pending");
    try {
      await action();
      setStatus("success");
    } catch {
      setStatus("error");
    } finally {
      busy.current = false;
    }
  };
  const reset = () => setStatus("idle");
  const message =
    status === "error"
      ? t("music.feedback.error", "Could not save changes. Reload the item and try again.")
      : status === "success"
        ? t("music.feedback.success", "Changes saved.")
        : null;
  const feedback =
    status === "error" ? (
      <p role="alert" className="text-caption text-danger">
        {message}
      </p>
    ) : status === "success" ? (
      <p role="status" className="text-caption text-fg-muted">
        {message}
      </p>
    ) : null;
  return { run, reset, status, message, feedback, pending: status === "pending" };
}
