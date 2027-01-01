// Open Existing Repository (web/'s RepositoryCandidateModal): folders directly
// inside the Default Storage Location, as the Server classified them. A
// decision (open, use as the moved original, add as a separate Repository)
// goes through the Server's review of exactly that folder, whose risks must be
// acknowledged, bound to the review's token. Nothing here classifies a folder.
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Badge, Button, Skeleton, Spinner, type BadgeTone } from "lumilio-ui";
import { Checkbox } from "lumilio-ui/controls";
import { Dialog } from "lumilio-ui/overlays";
import { Group, Row } from "../../../components/ledger";
import { localizeAPIProblem, localizeProblemType } from "../../../lib/problem";
import { toast } from "../../../lib/toast";
import { storageRiskLabel } from "../model";
import { assessOpen, decideCandidate, loadCandidates, type Assessment, type CandidateAction, type RepositoryCandidate } from "./api";

const CONSENT_PROBLEMS = new Set(["https://lumilio.org/problems/storage/confirmation-required", "https://lumilio.org/problems/storage/assessment-stale"]);

function classificationLabel(classification: string): string {
  switch (classification) {
    case "registered_repository":
      return t("manage.repositories.candidates.registered");
    case "existing_repository":
      return t("manage.repositories.candidates.openable");
    case "empty_writable":
      return t("manage.repositories.candidates.emptyWritable");
    case "nonempty_unmarked":
      return t("manage.repositories.candidates.nonempty");
    case "marker_invalid":
      return t("manage.repositories.candidates.invalidMarker");
    case "identity_error":
      return t("manage.repositories.candidates.identityError");
    default:
      return t("manage.repositories.candidates.unavailableStatus");
  }
}

const actionLabel = (action: CandidateAction) =>
  action === "open" ? t("common.open") : action === "update_location" ? t("manage.repositories.hostAction.updateLocation") : t("manage.repositories.hostAction.addSeparate");
const confirmLabel = (action: CandidateAction) => (action === "add_separate" ? t("manage.repositories.candidates.addSeparateConfirm") : actionLabel(action));

const actionsOf = (candidate: RepositoryCandidate): CandidateAction[] => [
  ...(candidate.can_open ? (["open"] as const) : []),
  ...(candidate.allowed_resolutions?.includes("update_location") ? (["update_location"] as const) : []),
  ...(candidate.allowed_resolutions?.includes("add_separate") ? (["add_separate"] as const) : []),
];

const candidateTone = (classification: string): BadgeTone => {
  if (classification === "existing_repository" || classification === "empty_writable" || classification === "registered_repository") return "neutral";
  if (classification === "nonempty_unmarked") return "warning";
  return "danger";
};

/** `onChooseFolder`, where someone can choose one: a Repository that is not in the Default Storage Location. */
export function CandidatesDialog(props: { onClose: () => void; onDone: () => void; onChooseFolder?: () => void }) {
  const candidates = signal<RepositoryCandidate[] | null>(null);
  const failed = signal(false);
  const pending = signal<{ candidate: RepositoryCandidate; action: CandidateAction } | null>(null);
  const review = signal<Assessment | null>(null);
  const reviewing = signal(false);
  const reviewError = signal("");
  const notice = signal("");
  const acknowledged = signal(false);
  const busy = signal(false);
  const load = () => {
    failed.set(false);
    candidates.set(null);
    void loadCandidates().then(
      (list) => candidates.set(list),
      () => failed.set(true),
    );
  };
  load();

  async function assess(directory: string) {
    reviewing.set(true);
    reviewError.set("");
    review.set(null);
    acknowledged.set(false);
    try {
      review.set(await assessOpen(directory));
    } catch (error) {
      reviewError.set(localizeAPIProblem(error, t("manage.repositories.review.failed")));
    } finally {
      reviewing.set(false);
    }
  }
  function begin(candidate: RepositoryCandidate, action: CandidateAction) {
    notice.set("");
    pending.set({ candidate, action });
    void assess(candidate.directory_name);
  }
  function cancel() {
    pending.set(null);
    review.set(null);
    notice.set("");
  }
  const risks = () => review()?.risks ?? [];
  const confirmDisabled = () => busy() || !review() || Boolean(review()?.problem) || (risks().length > 0 && !acknowledged());

  async function confirm() {
    const target = pending();
    const current = review();
    if (!target || !current || confirmDisabled()) return;
    busy.set(true);
    const fallback = target.action === "open" ? t("manage.repositories.candidates.openFailed") : t("manage.repositories.candidates.resolveFailed");
    try {
      await decideCandidate(target.candidate.directory_name, target.action, { assessmentToken: current.token, acknowledgedRisks: risks() });
      toast(
        target.action === "open"
          ? t("manage.repositories.candidates.opened")
          : target.action === "update_location"
            ? t("manage.repositories.candidates.relocated")
            : t("manage.repositories.candidates.copyAdded"),
        { tone: "success" },
      );
      props.onDone();
    } catch (error) {
      const type = (error as { type?: string } | null)?.type ?? "";
      if (CONSENT_PROBLEMS.has(type)) {
        // The folder's facts changed: review them again.
        notice.set(localizeAPIProblem(error, fallback));
        void assess(target.candidate.directory_name);
      } else toast(localizeAPIProblem(error, fallback), { tone: "danger" });
    } finally {
      busy.set(false);
    }
  }

  return (
    <Dialog
      open
      size="lg"
      dismissible={!busy()}
      title={t("manage.repositories.candidates.title")}
      description={pending() ? t("manage.repositories.candidates.reviewTitle") : t("manage.repositories.candidates.description")}
      onClose={() => (pending() ? cancel() : props.onClose())}
      footer={
        pending() ? (
          <View class="flex-row gap-2">
            <Button variant="secondary" label={t("common.back")} disabled={busy()} onPress={cancel} />
            <Button variant="primary" label={confirmLabel(pending()!.action)} pending={busy()} disabled={confirmDisabled()} onPress={() => void confirm()} />
          </View>
        ) : (
          <View class="flex-row gap-2">
            <Button variant="secondary" label={t("common.close")} onPress={props.onClose} />
            <If when={props.onChooseFolder}>{(choose) => <Button label={t("manage.repositories.hostAction.chooseFolder")} onPress={() => choose()()} />}</If>
          </View>
        )
      }
    >
      {pending() ? (
        <View role="region" accessibilityLabel={t("manage.repositories.candidates.reviewTitle")} class="gap-3">
          <View>
            <Text class="text-sm font-medium text-fg">{pending()!.candidate.name || pending()!.candidate.directory_name}</Text>
            <Text class="font-mono text-xs text-fg-muted">{pending()!.candidate.directory_name}</Text>
          </View>
          {pending()!.action === "add_separate" ? <Alert tone="warning">{t("manage.repositories.candidates.copyConfirmation")}</Alert> : null}
          {reviewing() ? (
            <View role="status" class="flex-row items-center gap-2">
              <Spinner size={16} label={t("manage.repositories.review.assessing")} />
              <Text class="text-sm text-fg-muted">{t("manage.repositories.review.assessing")}</Text>
            </View>
          ) : null}
          {reviewError() ? (
            <Alert tone="danger" action={<Button size="sm" label={t("common.retry")} onPress={() => void assess(pending()!.candidate.directory_name)} />}>
              {reviewError()}
            </Alert>
          ) : null}
          {review()?.problem ? <Alert tone="danger">{localizeProblemType(`https://lumilio.org/problems/${review()!.problem}`, t("manage.repositories.review.unavailable"))}</Alert> : null}
          {notice() ? <Alert tone="neutral">{notice()}</Alert> : null}
          {review() && !review()!.problem && risks().length > 0 ? (
            <View class="gap-2 rounded-lg border border-border bg-bg-sunken p-3">
              {risks().map((risk) => (
                <Text class="text-sm text-fg">{storageRiskLabel(risk)}</Text>
              ))}
              <Checkbox label={t("manage.repositories.createRiskConfirmationTitle")} checked={acknowledged()} disabled={busy()} onChange={(value) => acknowledged.set(value)} />
            </View>
          ) : null}
        </View>
      ) : failed() ? (
        <Alert tone="danger" action={<Button size="sm" leadingIcon="lucide/refresh-cw" label={t("common.retry")} onPress={load} />}>
          {t("manage.repositories.candidates.unavailable")}
        </Alert>
      ) : candidates() === null ? (
        <View accessibilityState={{ busy: true }} class="gap-2">
          <Skeleton height={44} />
          <Skeleton height={44} />
        </View>
      ) : candidates()!.length === 0 ? (
        <Text class="text-sm text-fg-muted">{t("manage.repositories.candidates.empty")}</Text>
      ) : (
        <Group label={t("manage.repositories.candidates.title")}>
          {candidates()!.map((candidate) => {
            const [first, ...rest] = actionsOf(candidate);
            return (
              <Row
                testID={`repository-candidate-${candidate.directory_name}`}
                name={candidate.name || candidate.directory_name}
                mono={candidate.directory_name}
                state={<Badge tone={candidateTone(candidate.classification)}>{classificationLabel(candidate.classification)}</Badge>}
                action={first ? <Button size="sm" disabled={busy()} label={actionLabel(first)} onPress={() => begin(candidate, first)} /> : undefined}
                menu={rest.length > 0 ? rest.map((action) => ({ id: action, label: actionLabel(action) })) : undefined}
                onMenuSelect={(id) => begin(candidate, id as CandidateAction)}
              />
            );
          })}
        </Group>
      )}
    </Dialog>
  );
}
