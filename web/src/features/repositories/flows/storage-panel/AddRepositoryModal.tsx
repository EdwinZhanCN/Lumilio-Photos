import { useCallback, useEffect, useMemo, useState, type FormEvent } from "react";
import { FolderPlus, RefreshCw } from "lucide-react";
import { DefinitionList } from "@/components/ledger";
import {
  Alert,
  Badge,
  Button,
  Dialog,
  Disclosure,
  Field,
  Input,
  RadioGroup,
  Select,
  Skeleton,
  Spinner,
} from "@lumilio/ui";
import { useMessage } from "@/features/notifications";
import { useI18n } from "@/lib/i18n.tsx";
import {
  localizeAPIProblem,
  localizeProblemType,
  normalizeProblem,
} from "@/lib/http-commons/problem";
import { useCreateRepository } from "../../api/useCreateRepository";
import { useRepositoryCandidates } from "../../api/useRepositoryCandidates";
import { useStorageAssessment } from "../../api/useStorageAssessment";
import { useStorageLocations } from "../../api/useStorageLocations";
import {
  StorageStrategyPicker,
  type RepositoryStorageStrategy,
} from "../../components/StorageStrategyPicker";
import { StorageRiskConfirmation } from "../../components/StorageRiskConfirmation";
import { ProblemRecoveryLink } from "@/components/problem/ProblemRecoveryLink";
import {
  validateRepositoryDirectoryName,
  validateRepositoryName,
  type RepositoryDirectoryNameError,
  type RepositoryNameError,
} from "../../model/repositorySetup";
import { getStorageEntityDisplayName } from "../../model/storageEntities";

type CreateRepositoryStep = 0 | 1 | 2 | 3;

/**
 * A create that ended in a Repository conflict the user must resolve through
 * another journey (Open Existing, reconnect, diagnose). The Storage Location
 * and folder are retained so that journey starts where the user already was.
 */
export type CreateRepositoryRecovery = {
  conflictType: string;
  storageLocationId: string;
  directoryName: string;
  repositoryId?: string;
};

const RECOVERABLE_CONFLICTS = new Set([
  "existing_repository_found",
  "repository_identity",
  "repository_marker_invalid",
]);

const CONSENT_PROBLEMS = new Set([
  "https://lumilio.org/problems/storage/confirmation-required",
  "https://lumilio.org/problems/storage/assessment-stale",
]);

export default function AddRepositoryModal({
  isOpen,
  onClose,
  canRequestStorageLocation = false,
  onRequestStorageLocation,
  showServerCandidates = false,
  onRecoveryRequired,
  initialStorageLocationId,
}: {
  isOpen: boolean;
  onClose: () => void;
  canRequestStorageLocation?: boolean;
  onRequestStorageLocation?: () => void;
  showServerCandidates?: boolean;
  onRecoveryRequired?: (recovery: CreateRepositoryRecovery) => void;
  initialStorageLocationId?: string;
}) {
  const { t } = useI18n();
  const showMessage = useMessage();
  const createRepositoryMutation = useCreateRepository();
  const storageLocationsQuery = useStorageLocations();
  const candidatesQuery = useRepositoryCandidates(isOpen && showServerCandidates);
  const [name, setName] = useState("");
  const [directoryName, setDirectoryName] = useState("");
  const [directoryNameCustomized, setDirectoryNameCustomized] = useState(false);
  const [storageLocationId, setStorageLocationId] = useState("");
  const [storageStrategy, setStorageStrategy] = useState<RepositoryStorageStrategy>("date");
  const [riskAcknowledged, setRiskAcknowledged] = useState(false);
  const [reviewNotice, setReviewNotice] = useState<string | null>(null);
  const [submitError, setSubmitError] = useState<string | null>(null);
  const [submitProblem, setSubmitProblem] = useState<unknown>(null);
  const [step, setStep] = useState<CreateRepositoryStep>(0);
  const [folderOpen, setFolderOpen] = useState(false);
  const nameError = validateRepositoryName(name);
  const nameErrorMessage = repositoryNameErrorMessage(nameError, t);
  const directoryNameError = validateRepositoryDirectoryName(directoryName);
  const directoryNameErrorMessage = repositoryDirectoryNameErrorMessage(directoryNameError, t);
  const basicStepValid = nameError === null && directoryNameError === null;

  const storageLocations = storageLocationsQuery.data?.storage_locations ?? [];
  const activeStorageLocations = useMemo(
    () => storageLocations.filter((location) => Boolean(location.id)),
    [storageLocations],
  );
  const selectedStorageLocation = useMemo(
    () => storageLocations.find((location) => location.id === storageLocationId),
    [storageLocationId, storageLocations],
  );
  const creatableCandidates = useMemo(
    () => (candidatesQuery.data?.candidates ?? []).filter((candidate) => candidate.can_create),
    [candidatesQuery.data?.candidates],
  );
  // The Server reviews the actual target (this Storage Location, this folder)
  // when the Review step opens. Candidates only suggest folder names; they
  // never supply the risks of a different location.
  const reviewEnabled = isOpen && step === 3 && Boolean(storageLocationId) && basicStepValid;
  const assessmentQuery = useStorageAssessment(
    { intent: "create_repository", storageLocationId, directoryName },
    reviewEnabled,
  );
  const assessment = reviewEnabled ? assessmentQuery.data : undefined;
  const reviewRisks = useMemo(() => assessment?.risks ?? [], [assessment?.risks]);
  const reviewProblem = assessment?.problem
    ? localizeProblemType(
        `https://lumilio.org/problems/${assessment.problem}`,
        t,
        t(
          "manage.repositories.review.unavailable",
          "This target cannot be used for a Repository right now.",
        ),
      )
    : null;
  const assessmentToken = assessment?.token;
  // An acknowledgement belongs to one token. New facts, a new token, a new review.
  useEffect(() => {
    setRiskAcknowledged(false);
  }, [assessmentToken]);

  useEffect(() => {
    if (!isOpen || activeStorageLocations.length === 0) return;
    setStorageLocationId((current) => {
      if (
        initialStorageLocationId &&
        activeStorageLocations.some((root) => root.id === initialStorageLocationId)
      ) {
        return initialStorageLocationId;
      }
      if (activeStorageLocations.some((root) => root.id === current)) return current;
      return (
        activeStorageLocations.find((root) => root.kind === "default")?.id ??
        activeStorageLocations[0]?.id ??
        ""
      );
    });
  }, [activeStorageLocations, initialStorageLocationId, isOpen]);

  const resetForm = useCallback(() => {
    setName("");
    setDirectoryName("");
    setDirectoryNameCustomized(false);
    setStorageLocationId("");
    setStorageStrategy("date");
    setRiskAcknowledged(false);
    setReviewNotice(null);
    setSubmitError(null);
    setFolderOpen(false);
    setStep(0);
  }, []);

  const handleClose = useCallback(() => {
    if (createRepositoryMutation.isPending) return;
    resetForm();
    onClose();
  }, [createRepositoryMutation.isPending, onClose, resetForm]);

  const handleSubmit = useCallback(
    async (event: FormEvent<HTMLFormElement>) => {
      event.preventDefault();
      if (step < 3) {
        if (
          (step === 0 &&
            (validateRepositoryName(name) || validateRepositoryDirectoryName(directoryName))) ||
          (step === 1 && !storageLocationId) ||
          createRepositoryMutation.isPending
        ) {
          return;
        }
        setStep((step + 1) as CreateRepositoryStep);
        return;
      }
      if (
        validateRepositoryName(name) ||
        validateRepositoryDirectoryName(directoryName) ||
        createRepositoryMutation.isPending
      )
        return;
      if (!storageLocationId || !assessment || assessment.problem) return;
      if (reviewRisks.length > 0 && !riskAcknowledged) return;

      setSubmitError(null);
      setSubmitProblem(null);
      setReviewNotice(null);
      try {
        await createRepositoryMutation.createRepository({
          name,
          directoryName,
          storageLocationId,
          storageStrategy,
          assessmentToken: assessment.token,
          acknowledgedRisks: reviewRisks,
        });
        showMessage("success", t("manage.repositories.createSuccess", { name }));
        resetForm();
        onClose();
      } catch (error) {
        const problem = normalizeProblem(error);
        if (problem.kind === "problem" && CONSENT_PROBLEMS.has(problem.type)) {
          // The target's facts changed between review and command, or the
          // acknowledgement did not cover them: review the current facts again.
          setRiskAcknowledged(false);
          setReviewNotice(localizeAPIProblem(error, t, t("manage.repositories.createFailed")));
          void assessmentQuery.refetch();
          return;
        }
        if (
          problem.kind === "problem" &&
          problem.conflictType &&
          RECOVERABLE_CONFLICTS.has(problem.conflictType) &&
          onRecoveryRequired
        ) {
          const recovery: CreateRepositoryRecovery = {
            conflictType: problem.conflictType,
            storageLocationId,
            directoryName,
            repositoryId: problem.repositoryID,
          };
          resetForm();
          onClose();
          onRecoveryRequired(recovery);
          return;
        }
        setSubmitError(localizeAPIProblem(error, t, t("manage.repositories.createFailed")));
        setSubmitProblem(error);
      }
    },
    [
      assessment,
      assessmentQuery,
      createRepositoryMutation,
      directoryName,
      name,
      onClose,
      onRecoveryRequired,
      resetForm,
      reviewRisks,
      riskAcknowledged,
      showMessage,
      storageLocationId,
      storageStrategy,
      step,
      t,
    ],
  );

  const FORM_ID = "create-repository-form";
  const totalSteps = 4;
  const submitting = createRepositoryMutation.isPending;

  const nextDisabled =
    (step === 0 && !basicStepValid) || (step === 1 && !storageLocationId) || submitting;
  const createDisabled =
    submitting ||
    !assessment ||
    Boolean(assessment.problem) ||
    (reviewRisks.length > 0 && !riskAcknowledged);

  const stepHeading: Record<CreateRepositoryStep, { title: string; description: string }> = {
    0: {
      title: t("manage.repositories.createWizard.detailsTitle", "Name the Repository"),
      description: t(
        "manage.repositories.createWizard.detailsDescription",
        "Choose the name shown in Lumilio. The storage folder follows it unless you customize the folder below.",
      ),
    },
    1: {
      title: t("manage.repositories.createWizard.locationTitle", "Choose a Storage Location"),
      description: t(
        "manage.repositories.createWizard.locationDescription",
        "A Storage Location is an authorized parent location. Lumilio creates this Repository as its direct child.",
      ),
    },
    2: {
      title: t("manage.repositories.createWizard.layoutTitle", "Choose how new files are placed"),
      description: t(
        "manage.repositories.createWizard.layoutDescription",
        "This controls the on-disk layout for future imports and cannot be changed after creation.",
      ),
    },
    3: {
      title: t("manage.repositories.createWizard.reviewTitle", "Review and create"),
      description: t(
        "manage.repositories.createWizard.reviewDescription",
        "Confirm the Repository identity and its permanent storage layout before creating it.",
      ),
    },
  };

  const locationOptions = activeStorageLocations.map((location) => ({
    value: location.id,
    label: getStorageEntityDisplayName(location, t),
    description: t("manage.repositories.storageLocationRepositoryCount", "{{count}} Repositories", {
      count: location.repository_count ?? 0,
    }),
  }));

  return (
    <Dialog
      open={isOpen}
      onOpenChange={(open) => {
        if (!open) handleClose();
      }}
      size="md"
      step={{ current: step + 1, total: totalSteps }}
      title={t("manage.repositories.createTitle", "Add Repository")}
      description={stepHeading[step].description}
      secondaryAction={
        step > 0
          ? {
              label: t("common.back", "Back"),
              onClick: () => setStep((step - 1) as CreateRepositoryStep),
              disabled: submitting,
            }
          : undefined
      }
      primaryAction={
        step < 3
          ? {
              label: t("common.next", "Next"),
              form: FORM_ID,
              disabled: nextDisabled,
            }
          : {
              label: t("manage.repositories.createSubmit", "Create Repository"),
              form: FORM_ID,
              pending: submitting,
              disabled: createDisabled,
            }
      }
      error={
        submitError ? (
          <Alert tone="danger" action={<ProblemRecoveryLink problem={submitProblem} />}>
            {submitError}
          </Alert>
        ) : undefined
      }
    >
      <form id={FORM_ID} onSubmit={handleSubmit} className="flex min-h-64 flex-col gap-4">
        <h3 className="text-body font-medium">{stepHeading[step].title}</h3>

        {step === 0 ? (
          <>
            <Field
              label={t("manage.repositories.createNameLabel", "Repository name")}
              hint={t(
                "manage.repositories.createNameHint",
                "This display name can be changed later without moving files.",
              )}
              error={name.length > 0 && nameError ? nameErrorMessage : undefined}
              required
            >
              <Input
                value={name}
                onChange={(event) => {
                  const nextName = event.target.value;
                  setName(nextName);
                  if (!directoryNameCustomized) setDirectoryName(nextName);
                }}
                placeholder={t("manage.repositories.createNamePlaceholder", "Family Media")}
                disabled={submitting}
                autoFocus
              />
            </Field>

            <Disclosure
              open={folderOpen || directoryNameError !== null}
              onOpenChange={setFolderOpen}
              title={t(
                "manage.repositories.createWizard.advancedFolder",
                "Advanced: storage folder",
              )}
            >
              <div className="flex flex-col gap-3 pt-2">
                <Field
                  label={t("manage.repositories.createDirectoryLabel", "Storage folder")}
                  hint={t(
                    "manage.repositories.createDirectoryHint",
                    "A stable folder directly inside the selected Storage Location.",
                  )}
                  error={
                    directoryName.length > 0 && directoryNameError
                      ? directoryNameErrorMessage
                      : undefined
                  }
                  required
                >
                  <Input
                    value={directoryName}
                    onChange={(event) => {
                      setDirectoryName(event.target.value);
                      setDirectoryNameCustomized(true);
                    }}
                    placeholder={t(
                      "manage.repositories.createDirectoryPlaceholder",
                      "family-media",
                    )}
                    disabled={submitting}
                    className="font-mono"
                  />
                </Field>
                {showServerCandidates && creatableCandidates.length > 0 ? (
                  <div
                    className="flex flex-wrap gap-2"
                    role="group"
                    aria-label={t(
                      "manage.repositories.candidates.emptyWritable",
                      "Empty and writable",
                    )}
                  >
                    {creatableCandidates.map((candidate) => (
                      <Button
                        key={candidate.directory_name}
                        size="sm"
                        aria-pressed={directoryName === candidate.directory_name}
                        className={
                          directoryName === candidate.directory_name
                            ? "border-accent! bg-accent-soft"
                            : undefined
                        }
                        onClick={() => {
                          setDirectoryName(candidate.directory_name ?? "");
                          setDirectoryNameCustomized(true);
                        }}
                      >
                        {candidate.directory_name}
                        {candidate.mount_point ? (
                          <Badge>{t("manage.repositories.candidates.mountPoint", "mounted")}</Badge>
                        ) : null}
                      </Button>
                    ))}
                  </div>
                ) : null}
              </div>
            </Disclosure>
          </>
        ) : null}

        {step === 1 ? (
          <>
            {storageLocationsQuery.isLoading ? (
              <div className="flex flex-col gap-2" aria-busy="true">
                <Skeleton className="h-5 w-48" />
                <Skeleton className="h-5 w-40" />
              </div>
            ) : activeStorageLocations.length === 0 ? (
              <p className="text-body text-fg-muted">
                {t("manage.repositories.storageLocationEmpty", "No writable location")}
              </p>
            ) : (
              <Field
                label={t("manage.repositories.storageLocationLabel", "Storage Location")}
                required
              >
                {locationOptions.length <= 5 ? (
                  <RadioGroup
                    value={storageLocationId}
                    onValueChange={(next) => {
                      setStorageLocationId(next);
                      setRiskAcknowledged(false);
                    }}
                    disabled={submitting}
                    options={locationOptions}
                  />
                ) : (
                  <Select
                    value={storageLocationId}
                    onValueChange={(next) => {
                      setStorageLocationId(next);
                      setRiskAcknowledged(false);
                    }}
                    disabled={submitting}
                    options={locationOptions.map(({ value, label }) => ({ value, label }))}
                  />
                )}
              </Field>
            )}
            <p className="text-caption text-fg-muted">
              {t(
                "manage.repositories.storageLocationHint",
                "A Storage Location can contain multiple Repositories. Authorize external Storage Locations in the Desktop Control Panel.",
              )}
            </p>
            {!storageLocationsQuery.isLoading &&
            activeStorageLocations.length === 0 &&
            canRequestStorageLocation ? (
              <Button
                className="self-start"
                leadingIcon={<FolderPlus />}
                onClick={onRequestStorageLocation}
              >
                {t(
                  "manage.repositories.hostAction.requestLocation",
                  "Request a Storage Location from Desktop",
                )}
              </Button>
            ) : null}
            {storageLocationsQuery.isError ? (
              <Alert tone="danger">
                {t(
                  "manage.repositories.storageLocationError",
                  "Storage Locations are unavailable.",
                )}
              </Alert>
            ) : null}
          </>
        ) : null}

        {step === 2 ? (
          <StorageStrategyPicker
            value={storageStrategy}
            onChange={setStorageStrategy}
            disabled={submitting}
            idPrefix="manage-repository"
          />
        ) : null}

        {step === 3 ? (
          <>
            <DefinitionList
              labelWidth={128}
              items={[
                { label: t("manage.repositories.createNameLabel", "Repository name"), value: name },
                {
                  label: t("manage.repositories.createDirectoryLabel", "Storage folder"),
                  value: <span className="font-mono text-mono">{directoryName}</span>,
                },
                {
                  label: t("manage.repositories.storageLocationLabel", "Storage Location"),
                  value: selectedStorageLocation
                    ? getStorageEntityDisplayName(selectedStorageLocation, t)
                    : null,
                },
                {
                  label: t("manage.repositories.storageStrategy.label", "Storage layout"),
                  value: storageStrategyLabel(storageStrategy, t),
                },
              ]}
            />
            {assessmentQuery.isPending && reviewEnabled ? (
              <div className="flex items-center gap-2 text-body text-fg-muted" role="status">
                <Spinner size={16} label={null} />
                {t("manage.repositories.review.assessing", "Reviewing the storage target…")}
              </div>
            ) : null}
            {assessmentQuery.isError ? (
              <Alert
                tone="danger"
                action={
                  <Button
                    size="sm"
                    leadingIcon={<RefreshCw />}
                    onClick={() => void assessmentQuery.refetch()}
                  >
                    {t("manage.repositories.review.retry", "Review again")}
                  </Button>
                }
              >
                {localizeAPIProblem(
                  assessmentQuery.error,
                  t,
                  t(
                    "manage.repositories.review.failed",
                    "The storage target could not be reviewed.",
                  ),
                )}
              </Alert>
            ) : null}
            {reviewProblem ? <Alert tone="warning">{reviewProblem}</Alert> : null}
            {reviewNotice ? <Alert tone="neutral">{reviewNotice}</Alert> : null}
            {assessment && !assessment.problem ? (
              <StorageRiskConfirmation
                risks={reviewRisks}
                checked={riskAcknowledged}
                onChange={setRiskAcknowledged}
                disabled={submitting}
              />
            ) : null}
          </>
        ) : null}
      </form>
    </Dialog>
  );
}

function storageStrategyLabel(
  strategy: RepositoryStorageStrategy,
  t: ReturnType<typeof useI18n>["t"],
): string {
  switch (strategy) {
    case "flat":
      return t("manage.repositories.storageStrategy.flatLabel", "Single folder");
    case "cas":
      return t("manage.repositories.storageStrategy.casLabel", "Content addressed");
    default:
      return t("manage.repositories.storageStrategy.dateLabel", "By date");
  }
}

function repositoryNameErrorMessage(
  error: RepositoryNameError | null,
  t: ReturnType<typeof useI18n>["t"],
): string {
  switch (error) {
    case "required":
      return t("manage.repositories.createNameRequired", "Enter a Repository name.");
    case "leadingOrTrailingSpace":
      return t(
        "manage.repositories.createNameEdgeSpace",
        "The name cannot start or end with a space.",
      );
    case "tooManyCharacters":
      return t(
        "manage.repositories.createNameTooManyCharacters",
        "The name cannot exceed 80 characters.",
      );
    case "tooManyBytes":
      return t(
        "manage.repositories.createNameTooManyBytes",
        "The name cannot exceed 240 UTF-8 bytes.",
      );
    case "controlCharacter":
      return t(
        "manage.repositories.createNameControlCharacter",
        "The name cannot contain control characters.",
      );
    default:
      return "";
  }
}

function repositoryDirectoryNameErrorMessage(
  error: RepositoryDirectoryNameError | null,
  t: ReturnType<typeof useI18n>["t"],
): string {
  switch (error) {
    case "required":
      return t("manage.repositories.createDirectoryRequired", "Enter a storage folder.");
    case "leadingOrTrailingSpace":
      return t(
        "manage.repositories.createDirectoryEdgeSpace",
        "The storage folder cannot start or end with a space.",
      );
    case "tooManyCharacters":
      return t(
        "manage.repositories.createDirectoryTooManyCharacters",
        "The storage folder cannot exceed 80 characters.",
      );
    case "tooManyBytes":
      return t(
        "manage.repositories.createDirectoryTooManyBytes",
        "The storage folder is too long when encoded for the filesystem.",
      );
    case "controlCharacter":
      return t(
        "manage.repositories.createDirectoryControlCharacter",
        "The storage folder cannot contain control characters.",
      );
    case "unsupportedCharacter":
      return t(
        "manage.repositories.createDirectoryUnsupportedCharacter",
        "Use only letters, numbers, spaces, hyphens, and underscores.",
      );
    default:
      return "";
  }
}
