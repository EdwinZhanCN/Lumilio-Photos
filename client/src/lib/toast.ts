// The app's one toaster (plan layout: lib/toast): `toast` from anywhere, the
// Toaster mounted once by the shell. Every message is also kept as a
// notification (web/'s useMessage).
import { t } from "nsh/i18n";
import { createToaster, type ToastMessage } from "lumilio-ui/toast";
import { addNotification } from "./notifications";

const toaster = createToaster();
export const Toaster = toaster.Toaster;

type Options = Omit<ToastMessage, "dismissLabel" | "title"> & { duration?: number };

/** Shows a message; an `action` (Undo) runs once and dismisses it. */
export function toast(title: string, options: Options = {}): string {
  const { duration, ...message } = options;
  addNotification(title, message.tone);
  return toaster.show({ ...message, title, dismissLabel: t("common.close") }, { duration });
}

/** A timeout (ms) no work reaches; the toaster ends a toast of 0 at once. */
const AS_LONG_AS_IT_TAKES = 1e9;

/**
 * Says that work is under way, with a `detail` that changes as it goes, until
 * the function it returns is called or the user closes it; Cancel calls
 * `cancel`. It is no notification: how the work ended is.
 */
export function progressToast(title: string, detail: () => string, cancel: () => void): () => void {
  const id = toaster.show({ title, detail, action: { label: t("common.cancel"), onPress: cancel }, dismissLabel: t("common.close") }, { duration: AS_LONG_AS_IT_TAKES });
  return () => toaster.dismiss(id);
}
