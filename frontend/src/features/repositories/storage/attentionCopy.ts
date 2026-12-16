// web/'s attentionCopy on nsh/i18n: the sentence and one-line explanation for
// a Repository that needs the person; a state that never needs attention reads
// as the generic sentence with no explanation.
import { t } from "nsh/i18n";
import type { RepositoryState } from "./viewModel";

export function repositoryAttentionCopy(state: RepositoryState, name: string): { title: string; description: string } {
  switch (state) {
    case "offline":
      return { title: t("storagePanel.attention.offline", { name }), description: t("storagePanel.attention.offlineHint") };
    case "identity_error":
      return { title: t("storagePanel.attention.identityError", { name }), description: t("storagePanel.attention.identityErrorHint") };
    case "recovery_required":
      return { title: t("storagePanel.attention.recoveryRequired", { name }), description: t("storagePanel.attention.recoveryRequiredHint") };
    case "low_space":
      return { title: t("storagePanel.attention.lowSpace", { name }), description: t("storagePanel.attention.lowSpaceHint") };
    case "read_only":
      return { title: t("storagePanel.attention.readOnly", { name }), description: t("storagePanel.attention.readOnlyHint") };
    default:
      return { title: t("storagePanel.attention.generic", { name }), description: "" };
  }
}
