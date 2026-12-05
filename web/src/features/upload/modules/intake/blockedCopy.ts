import type { TFunction } from "i18next";
import type { BlockedReason } from "../../model/blocked.ts";

/** One sentence per reason an upload cannot start. Each entry calls `t` with a literal key. */
export const blockedSentence: Record<BlockedReason, (t: TFunction) => string> = {
  offline: (t) =>
    t("upload.blocked.offline", "You are offline. Uploading needs a connection to the Server."),
  low_space: (t) =>
    t(
      "upload.blocked.lowSpace",
      "This Repository is paused because its Storage Location is low on writable space. Free space and wait for the capacity check before uploading.",
    ),
  unavailable: (t) =>
    t("upload.blocked.unavailable", "This Repository is not currently available for uploads."),
};
