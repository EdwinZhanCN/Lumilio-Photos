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
