// The Primary Repository decision (web/'s PrimarySetupPanel + usePrimarySetup):
// the Server reviews the fixed primary/ folder of the Default Storage Location,
// and the panel offers only what that review allows: create, adopt what is
// already there, or start fresh elsewhere through the host. The copy never
// guesses past the review state. Used by first-run setup and by the gate.
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, Field } from "lumilio-ui";
import { Checkbox, RadioList } from "lumilio-ui/controls";
import { DefinitionList } from "../../../components/ledger";
import { formatBytes } from "../../../lib/format";
import { tn } from "../../../lib/i18n";
import { chooseDefaultLocation, refused, connection, startFailureReason } from "../../connection";
import { localizeAPIProblem, localizeProblemType } from "../../../lib/problem";
import { repositoryNameErrorMessage, STORAGE_STRATEGIES, storageRiskLabel, strategyDescription, strategyLabel, validateRepositoryName, type StorageStrategy } from "../../repositories";
import { adoptPrimary, createPrimary, loadPrimaryTarget, reviewChanged, type PrimaryReview, type PrimaryTarget } from "../bootstrap/flow";

export type PrimarySetupOutcome = "created" | "adopted";

function defaultStorageCopy(state: string): string {
  switch (state) {
    case "offline":
      return t("auth.primarySetup.defaultStorage.offline");
    case "path_changed":
      return t("auth.primarySetup.defaultStorage.pathChanged");
    case "marker_missing":
      return t("auth.primarySetup.defaultStorage.markerMissing");
    case "marker_invalid":
      return t("auth.primarySetup.defaultStorage.markerInvalid");
    case "marker_unsupported":
      return t("auth.primarySetup.defaultStorage.markerUnsupported");
    case "identity_mismatch":
      return t("auth.primarySetup.defaultStorage.identityMismatch");
    case "repository_marker":
      return t("auth.primarySetup.defaultStorage.repositoryMarker");
    case "unregistered":
      return t("auth.primarySetup.defaultStorage.unregistered");
    default:
      return t("auth.primarySetup.defaultStorage.unavailable");
  }
}

function blockedReviewCopy(state: string): string {
  switch (state) {
    case "registered":
      return t("auth.primarySetup.blocked.registered");
    case "nonempty_unmarked":
      return t("auth.primarySetup.blocked.nonemptyUnmarked");
    case "marker_invalid":
      return t("auth.primarySetup.blocked.markerInvalid");
    case "marker_unsupported":
      return t("auth.primarySetup.blocked.markerUnsupported");
    default:
      return t("auth.primarySetup.blocked.unavailable");
  }
}

/** A value in web/'s `font-mono text-mono`. */
const mono = (value: string) => <Text class="font-mono text-xs text-fg">{value}</Text>;

export function PrimarySetupPanel(props: { variant: "bootstrap" | "gate"; onCompleted: (outcome: PrimarySetupOutcome) => void }) {
  const target = signal<PrimaryTarget | null>(null);
  const loading = signal(true);
  const loadFailed = signal(false);
  const name = signal("Primary Storage");
  const strategy = signal<StorageStrategy>("date");
  const acknowledged = signal(false);
  const pending = signal(false);
  const error = signal("");

  // An acknowledgement never outlives the facts it was given for.
  // The first load runs in the body, so it writes only when the answer
  // arrives; Check again (an event) clears the acknowledgement first.
  async function load() {
    try {
      target.set(await loadPrimaryTarget());
      loadFailed.set(false);
    } catch {
      loadFailed.set(true);
    } finally {
      loading.set(false);
    }
  }
  function refresh() {
    acknowledged.set(false);
    loading.set(true);
    return load();
  }
  void load();

  const review = (): PrimaryReview | undefined => target()?.target;
  const risks = () => review()?.assessment.risks ?? [];
  const risksAcknowledged = () => risks().length === 0 || acknowledged();
  const nameError = () => validateRepositoryName(name());
  const canAdopt = () => (review()?.actions ?? []).includes("adopt") && Boolean(review()?.existing?.repository_id);
  const canCreate = () => (review()?.actions ?? []).includes("create");
  const reviewProblem = () => {
    const problem = review()?.assessment.problem;
    return problem ? localizeProblemType(`https://lumilio.org/problems/${problem}`, t("auth.primaryRepository.targetUnavailable")) : "";
  };

  async function submit(action: () => Promise<void>, outcome: PrimarySetupOutcome) {
    if (pending()) return;
    pending.set(true);
    error.set("");
    try {
      await action();
      props.onCompleted(outcome);
    } catch (failure) {
      error.set(localizeAPIProblem(failure, t("auth.primaryRepository.error")));
      // The facts changed since the review was loaded: show the current ones.
      if (reviewChanged(failure)) await refresh();
    } finally {
      pending.set(false);
    }
  }

  // First-run screens carry 40 px controls; the later gate is an ordinary surface.
  const size = () => (props.variant === "bootstrap" ? "lg" : "md");

  // The desktop app of the Server's own computer chooses the folder here.
  const atServer = () => connection()?.local === true;
  async function chooseElsewhere() {
    if (pending()) return;
    pending.set(true);
    error.set("");
    try {
      if (await chooseDefaultLocation()) await refresh();
      else if (refused()) error.set(startFailureReason(refused()!) ?? refused()!);
    } catch (failure) {
      error.set(failure instanceof Error ? failure.message : String(failure));
    } finally {
      pending.set(false);
    }
  }
  const chooseFolder = () => (
    <View class="flex-row">
      <Button variant="secondary" size={size()} leadingIcon="lucide/folder-open" label={t("auth.primarySetup.chooseFolder")} disabled={pending()} onPress={() => void chooseElsewhere()} />
    </View>
  );
  const checkAgain = () => (
    <View class="flex-row">
      <Button variant="secondary" size={size()} leadingIcon="lucide/refresh-cw" label={t("auth.storageRecovery.checkAgain")} onPress={() => void refresh()} />
    </View>
  );
  const freshElsewhere = () => (
    <View class="gap-1">
      <Text role="header" accessibilityLevel={2} class="text-sm font-medium text-fg">
        {t("auth.primarySetup.freshElsewhere.title")}
      </Text>
      <Text class="text-sm text-fg-muted">
        {atServer() ? t("auth.primarySetup.freshElsewhere.here") : target()?.native_host ? t("auth.primarySetup.freshElsewhere.desktop") : t("auth.primarySetup.freshElsewhere.server")}
      </Text>
      {atServer() ? chooseFolder() : null}
    </View>
  );
  const riskConfirmation = () =>
    risks().length === 0 ? null : (
      <View class="gap-3 rounded-lg border border-border bg-bg-sunken p-3">
        <View class="gap-1">
          {risks().map((risk) => (
            <Text class="text-sm text-fg">{storageRiskLabel(risk)}</Text>
          ))}
        </View>
        <Checkbox
          label={t("manage.repositories.createRiskConfirmationTitle")}
          description={t("manage.repositories.createRiskConfirmationDescription")}
          checked={acknowledged()}
          disabled={pending()}
          onChange={(v) => acknowledged.set(v)}
        />
      </View>
    );

  return (
    <View class="gap-4">
      {error() ? <Alert tone="danger">{error()}</Alert> : null}
      {loading() && !target() ? (
        <Text class="py-6 text-sm text-fg-muted">{t("auth.primaryRepository.loading")}</Text>
      ) : loadFailed() || !target() ? (
        <View class="gap-3">
          <Alert tone="danger">{t("auth.primarySetup.loadFailed")}</Alert>
          {checkAgain()}
        </View>
      ) : target()!.default_storage && target()!.default_storage.state !== "ready" ? (
        <View class="gap-4">
          <Alert tone="warning" title={t("auth.primarySetup.defaultStorage.title")}>
            <View class="gap-1">
              <Text class="text-sm text-fg">{defaultStorageCopy(target()!.default_storage.state)}</Text>
              {target()!.default_storage.path ? <Text class="font-mono text-xs text-fg">{target()!.default_storage.path}</Text> : null}
            </View>
          </Alert>
          {freshElsewhere()}
          {checkAgain()}
        </View>
      ) : !review() ? (
        <View class="gap-4">
          <Alert tone="warning" title={t("auth.primaryRepository.targetUnavailable")} />
          {freshElsewhere()}
          {checkAgain()}
        </View>
      ) : canAdopt() ? (
        <View class="gap-4">
          <Alert tone="neutral" title={t("auth.primarySetup.adopt.title")}>
            {t("auth.primarySetup.adopt.body", { name: review()!.existing!.name || t("auth.primarySetup.adopt.unnamed") })}
          </Alert>
          <DefinitionList
            labelWidth={176}
            items={[
              { label: t("auth.primarySetup.adopt.identity"), value: mono(review()!.existing!.repository_id) },
              ...(review()!.recovery
                ? [
                    {
                      label: t("auth.primarySetup.adopt.heldTrash"),
                      value: tn("auth.primarySetup.adopt.heldTrashValue", review()!.recovery!.trash_files ?? 0, { size: formatBytes(review()!.recovery!.trash_bytes ?? 0) }),
                    },
                    { label: t("auth.primarySetup.adopt.studio"), value: String(review()!.recovery!.studio_records ?? 0) },
                    { label: t("auth.primarySetup.adopt.assetSidecars"), value: String(review()!.recovery!.asset_sidecar_files ?? 0) },
                    { label: t("auth.primarySetup.adopt.staging"), value: String(review()!.recovery!.staging_files ?? 0) },
                    { label: t("auth.primarySetup.adopt.unknown"), value: String(review()!.recovery!.unknown_files ?? 0) },
                  ]
                : []),
            ]}
          />
          {(review()!.layout_missing ?? []).length > 0 ? (
            <Text class="text-xs text-fg-muted">{t("auth.primarySetup.adopt.layoutRepair", { folders: (review()!.layout_missing ?? []).join(", ") })}</Text>
          ) : null}
          <Text class="text-sm text-fg-muted">{t("auth.primarySetup.adopt.disclosure")}</Text>
          {riskConfirmation()}
          <Button
            variant="primary"
            size={size()}
            fullWidth
            pending={pending()}
            label={t("auth.primarySetup.adopt.submit")}
            disabled={!review()!.assessment.token || !risksAcknowledged()}
            onPress={() => void submit(() => adoptPrimary(review()!), "adopted")}
          />
          {freshElsewhere()}
        </View>
      ) : !canCreate() ? (
        <View class="gap-4">
          <Alert tone="warning" title={t("auth.primarySetup.blocked.title")}>
            <View class="gap-1">
              <Text class="text-sm text-fg">{blockedReviewCopy(review()!.state)}</Text>
              {reviewProblem() && review()!.state === "unavailable" ? <Text class="text-sm text-fg">{reviewProblem()}</Text> : null}
            </View>
          </Alert>
          {freshElsewhere()}
          {checkAgain()}
        </View>
      ) : (
        <View class="gap-4">
          <Field
            size={size()}
            required
            label={t("auth.primaryRepository.name")}
            value={name()}
            disabled={pending()}
            error={name().length > 0 && nameError() ? repositoryNameErrorMessage(nameError()!) : undefined}
            hint={name().length > 0 && nameError() ? undefined : t("auth.primaryRepository.nameHint")}
            onChange={(v) => name.set(v)}
          />
          <View class="gap-1">
            <DefinitionList labelWidth={176} items={[{ label: t("auth.primaryRepository.storageLocation"), value: mono(target()!.default_storage?.path ?? "") }]} />
            <Text class="text-xs text-fg-muted">{atServer() ? t("auth.primaryRepository.storageLocationHintHere") : t("auth.primaryRepository.storageLocationHint")}</Text>
            {atServer() ? chooseFolder() : null}
          </View>
          <RadioList
            label={t("manage.repositories.storageStrategy.label")}
            value={strategy()}
            disabled={pending()}
            onChange={(v) => strategy.set(v as StorageStrategy)}
            options={STORAGE_STRATEGIES.map((value) => ({ value, title: strategyLabel(value), description: strategyDescription(value) }))}
          />
          <Alert tone="warning">{t("manage.repositories.storageStrategy.immutableHint")}</Alert>
          {reviewProblem() ? <Alert tone="warning">{reviewProblem()}</Alert> : null}
          {riskConfirmation()}
          <Button
            variant="primary"
            size={size()}
            fullWidth
            pending={pending()}
            label={props.variant === "bootstrap" ? t("auth.bootstrap.repository.submit") : t("auth.primaryRepository.submit")}
            disabled={nameError() !== null || !risksAcknowledged()}
            onPress={() => void submit(() => createPrimary(review()!, name(), strategy()), "created")}
          />
        </View>
      )}
    </View>
  );
}
