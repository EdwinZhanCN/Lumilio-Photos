import { useEffect, useMemo, useRef, useState } from "react";
import { CircleCheck } from "lucide-react";
import { useQueryClient } from "@tanstack/react-query";
import { Alert, Checkbox, Dialog, Field, Input, Spinner } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n";
import { localizeAPIProblem, localizeProblemReference } from "@/lib/http-commons/problem";
import { ProblemRecoveryLink } from "@/components/problem/ProblemRecoveryLink";
import { createUUID } from "@/lib/uuid";
import {
  type HostAction,
  type HostActionKind,
  type HostActionResolution,
  useCancelNativeHostAction,
  useCreateNativeHostAction,
  useNativeHostAction,
  useResolveNativeHostAction,
  useUnfinishedNativeHostActions,
} from "../../api/useNativeHostActions";
import {
  clearNativeHostActionID,
  loadNativeHostActionID,
  saveNativeHostActionID,
} from "../../state/nativeHostActionState";
import { PortableFactsNote } from "../../components/PortableFactsNote";
import { StorageRiskConfirmation } from "../../components/StorageRiskConfirmation";

const terminalStatuses = new Set(["succeeded", "failed", "cancelled", "expired"]);

export default function NativeHostActionModal({
  isOpen,
  kind,
  storageLocationId,
  repositoryId,
  onClose,
}: {
  isOpen: boolean;
  kind: HostActionKind;
  storageLocationId?: string;
  repositoryId?: string;
  onClose: () => void;
}) {
  const { t } = useI18n();
  const queryClient = useQueryClient();
  const createMutation = useCreateNativeHostAction();
  const resolveMutation = useResolveNativeHostAction();
  const cancelMutation = useCancelNativeHostAction();
  const [action, setAction] = useState<HostAction | null>(null);
  const [name, setName] = useState("");
  const [confirmSeparate, setConfirmSeparate] = useState(false);
  const [riskAcknowledged, setRiskAcknowledged] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const requestID = useRef(createUUID());
  const persistenceScope = storageLocationId || repositoryId || "new";
  const shouldPoll = Boolean(action?.id && !terminalStatuses.has(action.status ?? ""));
  const actionQuery = useNativeHostAction(action?.id ?? "", shouldPoll);
  const unfinishedQuery = useUnfinishedNativeHostActions(isOpen && !action);
  const busy = createMutation.isPending || resolveMutation.isPending || cancelMutation.isPending;

  useEffect(() => {
    if (actionQuery.data) setAction(actionQuery.data);
  }, [actionQuery.data]);

  useEffect(() => {
    if (!isOpen || action) return;
    const savedActionID = loadNativeHostActionID(kind, persistenceScope);
    if (savedActionID) {
      setAction({ id: savedActionID, status: "pending" } as HostAction);
    }
  }, [action, isOpen, kind, persistenceScope]);

  useEffect(() => {
    if (!isOpen || action || !unfinishedQuery.data) return;
    const recovered = unfinishedQuery.data.find(
      (candidate) =>
        candidate.kind === kind &&
        (candidate.storage_location_id ?? "") === (storageLocationId ?? "") &&
        (candidate.repository_id ?? "") === (repositoryId ?? ""),
    );
    if (recovered) setAction(recovered);
  }, [action, isOpen, kind, repositoryId, storageLocationId, unfinishedQuery.data]);

  useEffect(() => {
    if (!action?.id) return;
    if (terminalStatuses.has(action.status ?? "")) {
      clearNativeHostActionID(kind, persistenceScope);
      return;
    }
    saveNativeHostActionID(kind, persistenceScope, action.id);
  }, [action?.id, action?.status, kind, persistenceScope]);

  useEffect(() => {
    if (action?.status !== "succeeded") return;
    void Promise.all([
      queryClient.invalidateQueries({ queryKey: ["get", "/api/v1/storage/view"] }),
      queryClient.invalidateQueries({ queryKey: ["get", "/api/v1/storage/targets"] }),
    ]);
  }, [action?.status, queryClient]);

  useEffect(() => {
    if (isOpen) return;
    setAction(null);
    setName("");
    setConfirmSeparate(false);
    setRiskAcknowledged(false);
    setError(null);
    requestID.current = createUUID();
  }, [isOpen]);

  // An acknowledgement belongs to one review. When the Server presents a
  // different risk set, because the disk or folder changed under the
  // decision, the acknowledgement is asked for again.
  const reviewRisks = useMemo(
    () =>
      action?.result?.conflict?.type === "storage_risk"
        ? (action.result.conflict.risk_warnings ?? [])
        : [],
    [action?.result?.conflict],
  );
  const reviewKey = reviewRisks.join(",");
  useEffect(() => {
    setRiskAcknowledged(false);
  }, [reviewKey]);

  const title = hostActionTitle(kind, t);
  const purpose = hostActionPurpose(kind, t);
  const conflict = action?.result?.conflict;
  const allowedResolutions = useMemo(
    () => new Set(conflict?.allowed_resolutions ?? []),
    [conflict?.allowed_resolutions],
  );
  const status = action?.status ?? "";
  const stepIndex = !action ? 0 : terminalStatuses.has(status) ? 2 : 1;
  const submit = async () => {
    setError(null);
    try {
      const created = await createMutation.mutateAsync({
        params: { header: { "Idempotency-Key": requestID.current } },
        body: {
          kind,
          name: kind === "authorize_storage_location" ? name.trim() : undefined,
          purpose,
          storage_location_id: storageLocationId,
          repository_id: repositoryId,
          session_id: createUUID(),
          expires_in_seconds: 600,
        },
      });
      if (created.id) saveNativeHostActionID(kind, persistenceScope, created.id);
      setAction(created);
    } catch (reason: unknown) {
      setError(
        actionErrorMessage(
          reason,
          t,
          t(
            "manage.repositories.hostAction.createFailed",
            "The Desktop request could not be created.",
          ),
        ),
      );
    }
  };

  const resolve = async (resolution: HostActionResolution, acknowledgedRisks?: string[]) => {
    if (!action?.id) return;
    setError(null);
    try {
      const resolved = await resolveMutation.mutateAsync({
        params: { path: { id: action.id } },
        body: { resolution, acknowledged_risks: acknowledgedRisks },
      });
      setAction(resolved);
    } catch (reason: unknown) {
      setError(
        actionErrorMessage(
          reason,
          t,
          t(
            "manage.repositories.hostAction.resolveFailed",
            "The recovery decision could not be applied.",
          ),
        ),
      );
    }
  };

  // An expired, declined, or failed request is a finished outcome, not a lost
  // form: the next request starts from the retained form under a new
  // idempotency key.
  const restart = () => {
    clearNativeHostActionID(kind, persistenceScope);
    requestID.current = createUUID();
    setAction(null);
    setConfirmSeparate(false);
    setRiskAcknowledged(false);
    setError(null);
  };

  const cancel = async () => {
    if (!action?.id) {
      onClose();
      return;
    }
    setError(null);
    try {
      await cancelMutation.mutateAsync({ params: { path: { id: action.id } } });
      onClose();
    } catch (reason: unknown) {
      setError(
        actionErrorMessage(
          reason,
          t,
          t("manage.repositories.hostAction.cancelFailed", "The request could not be cancelled."),
        ),
      );
    }
  };

  const terminal = Boolean(action) && terminalStatuses.has(status);
  const waiting = action?.status === "pending" || action?.status === "running";
  const riskDecision = action?.status === "needs_decision" && conflict?.type === "storage_risk";
  const identityDecision =
    action?.status === "needs_decision" && Boolean(conflict) && !riskDecision;
  const finished = action?.status === "succeeded";
  const retryable = terminal && !finished;

  // Closing a request that is still open cancels it; a finished one just closes.
  const dismiss = () => {
    if (!action || terminal) onClose();
    else void cancel();
  };

  let primaryAction: Parameters<typeof Dialog>[0]["primaryAction"];
  let secondaryAction: Parameters<typeof Dialog>[0]["secondaryAction"];
  if (!action) {
    primaryAction = {
      label: t("manage.repositories.hostAction.send", "Send to Desktop"),
      onClick: () => void submit(),
      pending: createMutation.isPending,
    };
  } else if (riskDecision) {
    primaryAction = {
      label: t("manage.repositories.hostAction.confirmRisk", "Confirm and continue"),
      onClick: () => void resolve("confirm_risk", [...reviewRisks]),
      pending: resolveMutation.isPending,
      disabled: busy || !riskAcknowledged,
    };
  } else if (identityDecision) {
    if (allowedResolutions.has("add_separate")) {
      primaryAction = {
        label: t("manage.repositories.hostAction.addSeparate", "Add as separate Repository"),
        onClick: () => void resolve("add_separate"),
        disabled: busy || !confirmSeparate,
      };
    }
    if (allowedResolutions.has("update_location")) {
      secondaryAction = {
        label: t("manage.repositories.hostAction.updateLocation", "Use as moved original"),
        onClick: () => void resolve("update_location"),
        disabled: busy,
      };
    }
  } else if (finished) {
    primaryAction = { label: t("common.done", "Done"), onClick: onClose };
  } else if (retryable) {
    primaryAction = {
      label: t("manage.repositories.hostAction.sendAgain", "Send again"),
      onClick: restart,
    };
  }

  return (
    <Dialog
      open={isOpen}
      onOpenChange={(open) => {
        if (!open) dismiss();
      }}
      size="md"
      step={{ current: stepIndex + 1, total: 3 }}
      title={title}
      description={purpose}
      cancelLabel={terminal ? t("common.close", "Close") : undefined}
      hideCancel={finished}
      dismissible={!busy}
      primaryAction={primaryAction}
      secondaryAction={secondaryAction}
      error={error ? <Alert tone="danger">{error}</Alert> : undefined}
    >
      {!action ? (
        <div className="flex flex-col gap-4">
          {kind === "authorize_storage_location" ? (
            <Field label={t("manage.repositories.hostAction.locationName", "Location name")}>
              <Input
                value={name}
                onChange={(event) => setName(event.target.value)}
                placeholder={t(
                  "manage.repositories.hostAction.locationNamePlaceholder",
                  "External Archive",
                )}
                autoFocus
              />
            </Field>
          ) : null}
          {kind === "open_repository" ? <PortableFactsNote /> : null}
          <Alert tone="neutral">
            {t(
              "manage.repositories.hostAction.desktopApproval",
              "After you send this request, review it in Desktop and choose the folder on that computer. The Web app never submits a filesystem path.",
            )}
          </Alert>
        </div>
      ) : waiting ? (
        <div className="flex flex-col gap-2" role="status">
          <p className="flex items-center gap-2 text-body font-medium">
            <Spinner size={16} label={null} />
            {t("manage.repositories.hostAction.waiting", "Waiting for Desktop approval")}
          </p>
          <p className="text-body text-fg-muted">
            {t(
              "manage.repositories.hostAction.waitingHint",
              "Open Desktop Settings and choose Storage, review this request, then choose a folder locally.",
            )}
          </p>
          <p className="text-caption text-fg-subtle">
            {t("manage.repositories.hostAction.requestedBy", "Requested by {{actor}}", {
              actor:
                action.actor ||
                t("manage.repositories.hostAction.unknownActor", "Unknown administrator"),
            })}
          </p>
        </div>
      ) : riskDecision ? (
        <div className="flex flex-col gap-4">
          <p className="text-body text-fg-muted">
            {t(
              "manage.repositories.hostAction.riskHint",
              "Desktop chose a folder that Lumilio reviewed. Acknowledge its risks here, or in Desktop, to continue; nothing is written until then.",
            )}
          </p>
          <StorageRiskConfirmation
            risks={reviewRisks}
            checked={riskAcknowledged}
            onChange={setRiskAcknowledged}
            disabled={busy}
          />
        </div>
      ) : identityDecision ? (
        <div className="flex flex-col gap-4">
          <Alert
            tone="warning"
            title={t(
              "manage.repositories.hostAction.identityConflict",
              "This identity is already registered",
            )}
          >
            {t(
              "manage.repositories.hostAction.identityConflictHint",
              "Choose whether the selected folder is the moved original or an independent copy. No files will be deleted.",
            )}
          </Alert>
          {allowedResolutions.has("add_separate") ? (
            <Checkbox
              checked={confirmSeparate}
              onCheckedChange={setConfirmSeparate}
              label={t(
                "manage.repositories.hostAction.copyConfirmation",
                "I understand this creates a separate Repository identity and isolates copied private state before scanning.",
              )}
            />
          ) : null}
        </div>
      ) : finished ? (
        <p className="flex items-center gap-2 text-body" role="status">
          <CircleCheck aria-hidden className="size-4 shrink-0 text-success" />
          <span>
            <span className="font-medium">
              {t("manage.repositories.hostAction.completed", "Desktop request completed")}
            </span>
            {action.result?.name ? (
              <span className="block text-fg-muted">{action.result.name}</span>
            ) : null}
          </span>
        </p>
      ) : action.status === "expired" || action.status === "cancelled" ? (
        <Alert tone="neutral">
          {action.status === "expired"
            ? t(
                "manage.repositories.hostAction.expired",
                "The Desktop request expired before it was approved. Nothing was changed.",
              )
            : t(
                "manage.repositories.hostAction.cancelled",
                "The request was declined in Desktop or cancelled. Nothing was changed.",
              )}
        </Alert>
      ) : (
        <Alert tone="danger" action={<ProblemRecoveryLink problem={action.problem} />}>
          {localizeProblemReference(
            action.problem
              ? {
                  ...action.problem,
                  action: action.refusal?.action,
                  blockers: action.refusal?.blockers,
                  alternatives: action.refusal?.alternatives,
                }
              : undefined,
            t,
            t(
              "manage.repositories.hostAction.ended",
              "The Desktop request ended before it completed.",
            ),
          )}
        </Alert>
      )}
    </Dialog>
  );
}

function actionErrorMessage(
  reason: unknown,
  t: ReturnType<typeof useI18n>["t"],
  fallback: string,
): string {
  return localizeAPIProblem(reason, t, fallback);
}

function hostActionTitle(kind: HostActionKind, t: ReturnType<typeof useI18n>["t"]): string {
  switch (kind) {
    case "authorize_storage_location":
      return t("manage.repositories.hostAction.addLocation", "Add Storage Location");
    case "locate_storage_location":
      return t("manage.repositories.hostAction.locateLocation", "Reconnect Storage Location");
    case "locate_repository":
      return t("manage.repositories.hostAction.locateRepository", "Reconnect Repository");
    default:
      return t("manage.repositories.hostAction.openRepository", "Open Existing Repository");
  }
}

function hostActionPurpose(kind: HostActionKind, t: ReturnType<typeof useI18n>["t"]): string {
  switch (kind) {
    case "authorize_storage_location":
      return t(
        "manage.repositories.hostAction.addPurpose",
        "Choose and authorize a folder for Repositories",
      );
    case "locate_storage_location":
      return t(
        "manage.repositories.hostAction.locateLocationPurpose",
        "Choose the folder that holds this Storage Location now. Reconnect re-points the registration and its Repositories; it never moves files, and it needs the registered folder to be gone.",
      );
    case "locate_repository":
      return t(
        "manage.repositories.hostAction.locateRepositoryPurpose",
        "Choose the folder that holds this Repository now. Reconnect re-points the registration; it never moves files, and it needs the registered folder to be gone.",
      );
    default:
      return t(
        "manage.repositories.hostAction.openPurpose",
        "Choose a folder that contains an existing Repository",
      );
  }
}
