// web/'s getPasskeySupport / getPasskeySupportMessage for Settings: passkeys
// need a browser and a secure context (HTTPS or localhost). web/ reads
// `window.isSecureContext`; here the Server's browser capabilities say whether
// this origin is a secure context (`insecure_transport`). Anything else the
// Server refuses is explained by its Problem when the passkey is added.
import { t } from "nsh/i18n";
import { api } from "../../../lib/session";
import { passkeysAvailable } from "../../../platform/webauthn";

export type PasskeySupportReason = "browserOnly" | "secureContextRequired";

/** Null when passkeys can be offered here. */
export async function passkeySupportReason(): Promise<PasskeySupportReason | null> {
  if (!passkeysAvailable()) return "browserOnly";
  const { data } = await api.GET("/api/v1/auth/browser-capabilities");
  return (data as { insecure_transport?: boolean } | undefined)?.insecure_transport ? "secureContextRequired" : null;
}

export function passkeySupportMessage(reason: PasskeySupportReason): string {
  return reason === "browserOnly" ? t("auth.passkeySupport.browserOnly") : t("auth.passkeySupport.secureContextRequired");
}
