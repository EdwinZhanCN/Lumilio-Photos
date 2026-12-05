import { useEffect, useState } from "react";
import { RefreshCw } from "lucide-react";
import { Group, Row } from "@/components/ledger";
import {
  Alert,
  Badge,
  Button,
  Dialog,
  MenuItem,
  Skeleton,
  Spinner,
  type BadgeProps,
} from "@lumilio/ui";
import { useMessage } from "@/features/notifications";
import { useI18n } from "@/lib/i18n";
import {
  localizeAPIProblem,
  localizeProblemType,
  normalizeProblem,
} from "@/lib/http-commons/problem";
import {
  type RepositoryCandidate,
  useOpenRepositoryCandidate,
  useRepositoryCandidates,
  useResolveRepositoryCandidate,
} from "../../api/useRepositoryCandidates";
import { useStorageAssessment } from "../../api/useStorageAssessment";
import { PortableFactsNote } from "../../components/PortableFactsNote";
import { StorageRiskConfirmation } from "../../components/StorageRiskConfirmation";
import { ProblemRecoveryLink } from "@/components/problem/ProblemRecoveryLink";

type CandidateAction = "open" | "update_location" | "add_separate";

/** The Server asks for a fresh review of the same folder on these answers. */
const CONSENT_PROBLEMS = new Set([
  "https://lumilio.org/problems/storage/confirmation-required",
  "https://lumilio.org/problems/storage/assessment-stale",
]);

/**
 * Docker and standalone candidates: direct children of the Default Storage
 * Location the Server classified. A candidate only suggests a folder; the
 * decision to open it, use it as the moved original, or add it as a separate
 * Repository goes through the same Server review and the same risk
 * acknowledgement as a create, bound to that exact folder by the review's
 * token. Nothing here classifies the folder itself.
 */
export default function RepositoryCandidateModal({
  isOpen,
  onClose,
  focusDirectoryName,
}: {
  isOpen: boolean;
  onClose: () => void;
  /** The folder a create handed over, highlighted so the journey continues where it stopped. */
  focusDirectoryName?: string;
}) {
  const { t } = useI18n();
  const showMessage = useMessage();
  const candidatesQuery = useRepositoryCandidates(isOpen);
  const openMutation = useOpenRepositoryCandidate();
  const resolveMutation = useResolveRepositoryCandidate();
  const candidates = candidatesQuery.data?.candidates ?? [];
  const busy = openMutation.isPending || resolveMutation.isPending;
  const [pending, setPending] = useState<{ directoryName: string; action: CandidateAction } | null>(
    null,
  );
  const [acknowledged, setAcknowledged] = useState(false);
  const [reviewNotice, setReviewNotice] = useState<string | null>(null);

  const reviewQuery = useStorageAssessment(
    { intent: "open_repository", directoryName: pending?.directoryName },
    isOpen && pending !== null,
  );
  const review = pending ? reviewQuery.data : undefined;
  const reviewRisks = review?.risks ?? [];
  const reviewProblem = review?.problem
    ? localizeProblemType(
        `https://lumilio.org/problems/${review.problem}`,
        t,
        t(
          "manage.repositories.review.unavailable",
          "This target cannot be used for a Repository right now.",
        ),
      )
    : null;
  const reviewToken = review?.token;
  // An acknowledgement belongs to one token. New facts, a new token, a new review.
  useEffect(() => {
    setAcknowledged(false);
  }, [reviewToken]);

  const beginAction = (candidate: RepositoryCandidate, action: CandidateAction) => {
    if (!candidate.directory_name) return;
    setReviewNotice(null);
    setAcknowledged(false);
    setPending({ directoryName: candidate.directory_name, action });
  };

  const cancelAction = () => {
    setPending(null);
    setReviewNotice(null);
    setAcknowledged(false);
  };

  const confirmAction = async () => {
    if (!pending || !review || review.problem) return;
    if (reviewRisks.length > 0 && !acknowledged) return;
    const consent = { assessmentToken: review.token, acknowledgedRisks: reviewRisks };
    try {
      if (pending.action === "open") {
        await openMutation.openRepositoryCandidate(pending.directoryName, consent);
        showMessage(
          "success",
          t(
            "manage.repositories.candidates.opened",
            "Repository opened and its initial scan was queued.",
          ),
        );
      } else {
        await resolveMutation.resolveRepositoryCandidate(
          pending.directoryName,
          pending.action,
          consent,
        );
        showMessage(
          "success",
          pending.action === "update_location"
            ? t("manage.repositories.candidates.relocated", "Repository location updated.")
            : t("manage.repositories.candidates.copyAdded", "Separate Repository added."),
        );
      }
      cancelAction();
      onClose();
    } catch (reason: unknown) {
      const problem = normalizeProblem(reason);
      const fallback =
        pending.action === "open"
          ? t("manage.repositories.candidates.openFailed", "Repository could not be opened.")
          : t(
              "manage.repositories.candidates.resolveFailed",
              "Repository decision could not be applied.",
            );
      if (problem.kind === "problem" && CONSENT_PROBLEMS.has(problem.type)) {
        // The folder's facts changed between review and command, or the
        // acknowledgement did not cover them: review the current facts again.
        setAcknowledged(false);
        setReviewNotice(localizeAPIProblem(reason, t, fallback));
        void reviewQuery.refetch();
        return;
      }
      showMessage("error", localizeAPIProblem(reason, t, fallback));
    }
  };

  const confirmLabel = (action: CandidateAction) => {
    switch (action) {
      case "open":
        return t("common.open", "Open");
      case "update_location":
        return t("manage.repositories.hostAction.updateLocation", "Use as moved original");
      default:
        return t(
          "manage.repositories.candidates.addSeparateConfirm",
          "Yes, add as separate Repository",
        );
    }
  };
  const actionLabel = (action: CandidateAction) => {
    switch (action) {
      case "open":
        return t("common.open", "Open");
      case "update_location":
        return t("manage.repositories.hostAction.updateLocation", "Use as moved original");
      default:
        return t("manage.repositories.hostAction.addSeparate", "Add as separate Repository");
    }
  };
  const actionsOf = (candidate: RepositoryCandidate): CandidateAction[] => [
    ...(candidate.can_open ? (["open"] as const) : []),
    ...(candidate.allowed_resolutions?.includes("update_location")
      ? (["update_location"] as const)
      : []),
    ...(candidate.allowed_resolutions?.includes("add_separate") ? (["add_separate"] as const) : []),
  ];
  const reviewed = pending
    ? candidates.find((candidate) => candidate.directory_name === pending.directoryName)
    : undefined;
  // The folder a create handed over reads first, so the journey continues where it stopped.
  const ordered = [...candidates].sort(
    (a, b) =>
      Number(b.directory_name === focusDirectoryName) -
      Number(a.directory_name === focusDirectoryName),
  );
  const confirmDisabled =
    busy || !review || Boolean(review.problem) || (reviewRisks.length > 0 && !acknowledged);

  return (
    <Dialog
      open={isOpen}
      onOpenChange={(open) => {
        if (open) return;
        if (pending) cancelAction();
        else onClose();
      }}
      size="lg"
      title={t("manage.repositories.candidates.title", "Open Existing Repository")}
      description={
        pending
          ? t("manage.repositories.candidates.reviewTitle", "Folder review")
          : t(
              "manage.repositories.candidates.description",
              "Choose a folder directly inside the Default Storage Location.",
            )
      }
      cancelLabel={pending ? undefined : t("common.close", "Close")}
      dismissible={!busy}
      primaryAction={
        pending
          ? {
              label: confirmLabel(pending.action),
              onClick: () => void confirmAction(),
              pending: busy,
              disabled: confirmDisabled,
            }
          : undefined
      }
    >
      {pending ? (
        <section
          aria-label={t("manage.repositories.candidates.reviewTitle", "Folder review")}
          className="flex flex-col gap-3"
        >
          <div className="flex flex-col">
            <span className="text-body font-medium">{reviewed?.name || pending.directoryName}</span>
            <span className="font-mono text-mono text-fg-muted">{pending.directoryName}</span>
          </div>
          {pending.action === "add_separate" ? (
            <Alert tone="warning">
              {t(
                "manage.repositories.candidates.copyConfirmation",
                "Add this as a separate Repository? Lumilio will create a new identity and isolate copied private state. This is not synchronization or a backup link.",
              )}
            </Alert>
          ) : null}
          {pending.action === "open" ? <PortableFactsNote /> : null}
          {reviewQuery.isPending ? (
            <div className="flex items-center gap-2 text-body text-fg-muted" role="status">
              <Spinner size={16} label={null} />
              {t("manage.repositories.review.assessing", "Reviewing the storage target…")}
            </div>
          ) : null}
          {reviewQuery.isError ? (
            <Alert
              tone="danger"
              action={
                <Button size="sm" onClick={() => void reviewQuery.refetch()}>
                  {t("common.retry", "Retry")}
                </Button>
              }
            >
              {localizeAPIProblem(
                reviewQuery.error,
                t,
                t("manage.repositories.review.failed", "The target could not be reviewed."),
              )}
            </Alert>
          ) : null}
          {reviewProblem && review?.problem ? (
            <Alert
              tone="danger"
              action={
                <ProblemRecoveryLink
                  problem={{ type: `https://lumilio.org/problems/${review.problem}` }}
                />
              }
            >
              {reviewProblem}
            </Alert>
          ) : null}
          {reviewNotice ? <Alert tone="neutral">{reviewNotice}</Alert> : null}
          {review && !review.problem ? (
            <StorageRiskConfirmation
              risks={reviewRisks}
              checked={acknowledged}
              onChange={setAcknowledged}
              disabled={busy}
            />
          ) : null}
        </section>
      ) : candidatesQuery.isLoading ? (
        <div className="flex flex-col gap-2" aria-busy="true">
          <Skeleton className="h-11 w-full" />
          <Skeleton className="h-11 w-full" />
        </div>
      ) : candidatesQuery.isError ? (
        <Alert
          tone="danger"
          action={
            <Button
              size="sm"
              leadingIcon={<RefreshCw />}
              onClick={() => void candidatesQuery.refetch()}
            >
              {t("common.retry", "Retry")}
            </Button>
          }
        >
          {t(
            "manage.repositories.candidates.unavailable",
            "Repository candidates are unavailable.",
          )}
        </Alert>
      ) : candidates.length === 0 ? (
        <p className="text-body text-fg-muted">
          {t(
            "manage.repositories.candidates.empty",
            "No direct-child folders were found in the default Storage Location.",
          )}
        </p>
      ) : (
        <Group aria-label={t("manage.repositories.candidates.title", "Open Existing Repository")}>
          {ordered.map((candidate) => {
            const actions = actionsOf(candidate);
            const [first, ...rest] = actions;
            const focused =
              Boolean(focusDirectoryName) && candidate.directory_name === focusDirectoryName;
            const begin = (action: CandidateAction) => beginAction(candidate, action);
            return (
              <Row
                key={candidate.directory_name}
                data-testid="repository-candidate"
                data-directory={candidate.directory_name}
                name={candidate.name || candidate.directory_name}
                mono={candidate.directory_name}
                className={focused ? "bg-accent-soft" : undefined}
                state={
                  <span className="flex items-center gap-2">
                    {focused ? (
                      <Badge tone="accent">
                        {t("manage.repositories.candidates.found", "Found by your create")}
                      </Badge>
                    ) : null}
                    <Badge tone={candidateTone(candidate.classification)}>
                      {candidateLabel(candidate.classification, t)}
                    </Badge>
                  </span>
                }
                action={
                  first ? (
                    <Button size="sm" disabled={busy} onClick={() => begin(first)}>
                      {actionLabel(first)}
                    </Button>
                  ) : undefined
                }
                menu={
                  rest.length > 0 ? (
                    <>
                      {rest.map((action) => (
                        <MenuItem key={action} onSelect={() => begin(action)}>
                          {actionLabel(action)}
                        </MenuItem>
                      ))}
                    </>
                  ) : undefined
                }
              />
            );
          })}
        </Group>
      )}
    </Dialog>
  );
}

function candidateLabel(
  classification: string | undefined,
  t: ReturnType<typeof useI18n>["t"],
): string {
  switch (classification) {
    case "registered_repository":
      return t("manage.repositories.candidates.registered", "Registered");
    case "existing_repository":
      return t("manage.repositories.candidates.openable", "Ready to open");
    case "empty_writable":
      return t("manage.repositories.candidates.emptyWritable", "Empty and writable");
    case "nonempty_unmarked":
      return t("manage.repositories.candidates.nonempty", "Not a Repository");
    case "marker_invalid":
      return t("manage.repositories.candidates.invalidMarker", "Invalid Repository marker");
    case "identity_error":
      return t("manage.repositories.candidates.identityError", "Identity already registered");
    case "unavailable":
    default:
      return t("manage.repositories.candidates.unavailableStatus", "Unavailable");
  }
}

function candidateTone(classification: string | undefined): NonNullable<BadgeProps["tone"]> {
  if (classification === "existing_repository" || classification === "empty_writable") {
    return "neutral";
  }
  if (classification === "registered_repository") return "neutral";
  if (classification === "nonempty_unmarked") return "warning";
  return "danger";
}
