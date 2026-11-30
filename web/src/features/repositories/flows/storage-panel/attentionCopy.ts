import type { TFunction } from "i18next";
import type { RepositoryState } from "./storageViewModel";

/**
 * The sentence and the one-line explanation for a Repository that needs the
 * person. One literal `t` call per attention state, so the extractor keeps
 * each key; a state that never needs attention has no entry.
 */
export function repositoryAttentionCopy(
  t: TFunction,
  state: RepositoryState,
  name: string,
): { title: string; description: string } {
  switch (state) {
    case "offline":
      return {
        title: t("storagePanel.attention.offline", "{{name}} is offline.", { name }),
        description: t(
          "storagePanel.attention.offlineHint",
          "Its folder cannot be reached. Files on disk are untouched.",
        ),
      };
    case "identity_error":
      return {
        title: t(
          "storagePanel.attention.identityError",
          "{{name}} does not match its registration.",
          {
            name,
          },
        ),
        description: t(
          "storagePanel.attention.identityErrorHint",
          "Its folder holds a different identity than the one registered. Nothing was changed.",
        ),
      };
    case "recovery_required":
      return {
        title: t("storagePanel.attention.recoveryRequired", "{{name}} needs a recovery decision.", {
          name,
        }),
        description: t(
          "storagePanel.attention.recoveryRequiredHint",
          "Files from an earlier registration are waiting for you to keep or delete them.",
        ),
      };
    case "low_space":
      return {
        title: t("storagePanel.attention.lowSpace", "{{name}} is low on space.", { name }),
        description: t(
          "storagePanel.attention.lowSpaceHint",
          "New imports are paused until there is room again.",
        ),
      };
    case "read_only":
      return {
        title: t("storagePanel.attention.readOnly", "{{name}} is read-only.", { name }),
        description: t(
          "storagePanel.attention.readOnlyHint",
          "Its folder cannot be written to, so new imports are refused.",
        ),
      };
    default:
      return {
        title: t("storagePanel.attention.generic", "{{name}} needs attention.", { name }),
        description: "",
      };
  }
}
