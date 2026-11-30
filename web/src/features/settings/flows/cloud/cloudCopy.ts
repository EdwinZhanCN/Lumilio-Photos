import type { TFunction } from "i18next";

/** The words for a credential's state, one literal key each. */
export function credentialStatusLabel(status: string | undefined, t: TFunction): string {
  switch (status) {
    case "connected":
      return t("settings.cloud.status.connected", "Connected");
    case "pending_challenge":
      return t("settings.cloud.status.pendingChallenge", "Needs verification");
    case "error":
      return t("settings.cloud.status.error", "Error");
    case "disabled":
      return t("settings.cloud.status.disabled", "Disabled");
    default:
      return t("settings.cloud.status.unknown", "Unknown");
  }
}
