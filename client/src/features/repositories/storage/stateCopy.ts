// web/'s storageStateCopy on nsh/i18n: a label per Repository state.
import { t } from "nsh/i18n";
import type { RepositoryState, VerificationState } from "./viewModel";

const STATE_LABELS: Record<RepositoryState, () => string> = {
  available: () => t("storagePanel.state.available"),
  scanning: () => t("storagePanel.state.scanning"),
  importing: () => t("storagePanel.state.importing"),
  low_space: () => t("storagePanel.state.lowSpace"),
  paused: () => t("storagePanel.state.paused"),
  read_only: () => t("storagePanel.state.readOnly"),
  offline: () => t("storagePanel.state.offline"),
  identity_error: () => t("storagePanel.state.identityError"),
  recovery_required: () => t("storagePanel.state.recoveryRequired"),
  maintenance: () => t("storagePanel.state.maintenance"),
};

export const storageStateLabel = (state: RepositoryState) => STATE_LABELS[state]();

// web/'s verificationLabel and storageActionLabel (storageStateCopy,
// storageActionCopy): an unknown action code shows as its identifier.
const VERIFICATION_LABELS: Record<VerificationState, () => string> = {
  never: () => t("storagePanel.verificationBadge.never"),
  verified: () => t("storagePanel.verificationBadge.verified"),
  partial: () => t("storagePanel.verificationBadge.partial"),
  failed: () => t("storagePanel.verificationBadge.failed"),
};
export const verificationLabel = (state: VerificationState) => VERIFICATION_LABELS[state]();

const ACTION_LABELS: Record<string, () => string> = {
  verify: () => t("storagePanel.actionName.verify"),
  rename: () => t("storagePanel.actionName.rename"),
  detach: () => t("storagePanel.actionName.detach"),
  reconnect: () => t("storagePanel.actionName.reconnect"),
};
export const storageActionLabel = (code: string) => (Object.hasOwn(ACTION_LABELS, code) ? ACTION_LABELS[code]() : code);
