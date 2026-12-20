// web/'s AddRepositoryModal: Details (name, and the storage folder that
// follows it until edited) → Storage Location (the default preselected) →
// layout → Review. Review asks the Server to assess the exact target; its
// risks must be acknowledged before Create Repository.
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, Field, Spinner } from "lumilio-ui";
import { Checkbox, Disclosure, RadioList } from "lumilio-ui/controls";
import { Dialog } from "lumilio-ui/overlays";
import { DefinitionList } from "../../../components/ledger";
import { tn } from "../../../lib/i18n";
import { localizeAPIProblem, localizeProblemType } from "../../../lib/problem";
import { toast } from "../../../lib/toast";
import {
  repositoryNameErrorMessage,
  STORAGE_STRATEGIES,
  storageRiskLabel,
  strategyDescription,
  strategyLabel,
  validateRepositoryDirectoryName,
  validateRepositoryName,
  type StorageStrategy,
} from "../model";
import { assessCreate, createRepository, type Assessment } from "./api";
import type { StorageLocationGroup } from "./viewModel";

const STEP_TITLES = [
  () => t("manage.repositories.createWizard.detailsTitle"),
  () => t("manage.repositories.createWizard.locationTitle"),
  () => t("manage.repositories.createWizard.layoutTitle"),
  () => t("manage.repositories.createWizard.reviewTitle"),
];

export const locationName = (location: StorageLocationGroup) => (location.kind === "default" ? t("productTerms.defaultStorageLocation") : location.name);

export function AddRepositoryWizard(props: { open: boolean; locations: StorageLocationGroup[]; initialLocationId?: string; onClose: () => void; onCreated: () => void }) {
  const step = signal(0);
  const name = signal("");
  const directory = signal("");
  const directoryEdited = signal(false);
  const chosenLocation = signal<string | null>(null);
  const strategy = signal<StorageStrategy>("date");
  const assessment = signal<Assessment | null>(null);
  const assessing = signal(false);
  const acknowledged = signal(false);
  const error = signal("");
  const pending = signal(false);
  const folderOpen = signal(false);
  // A location's own Add Repository opens with it chosen (web/'s createStorageLocationId).
  const location = () => chosenLocation() ?? props.initialLocationId ?? props.locations.find((group) => group.kind === "default")?.id ?? props.locations[0]?.id ?? null;
  const nameError = () => validateRepositoryName(name());
  const directoryError = () => validateRepositoryDirectoryName(directory());
  const detailsValid = () => nameError() === null && directoryError() === null;
  const risks = () => assessment()?.risks ?? [];

  async function review() {
    assessing.set(true);
    assessment.set(null);
    acknowledged.set(false);
    error.set("");
    try {
      assessment.set(await assessCreate(location()!, directory()));
    } catch (failure) {
      error.set(localizeAPIProblem(failure, t("manage.repositories.createFailed")));
    } finally {
      assessing.set(false);
    }
  }
  function reset() {
    step.set(0);
    name.set("");
    directory.set("");
    directoryEdited.set(false);
    chosenLocation.set(null);
    strategy.set("date");
    assessment.set(null);
    error.set("");
    folderOpen.set(false);
  }
  function close() {
    if (pending()) return;
    reset();
    props.onClose();
  }
  async function create() {
    const current = assessment();
    if (!current || current.problem || (risks().length > 0 && !acknowledged()) || pending()) return;
    pending.set(true);
    error.set("");
    try {
      await createRepository({
        name: name(),
        directoryName: directory(),
        storageLocationId: location()!,
        storageStrategy: strategy(),
        assessmentToken: current.token,
        acknowledgedRisks: risks(),
      });
      toast(t("manage.repositories.createSuccess", { name: name() }), { tone: "success" });
      pending.set(false);
      reset();
      props.onCreated();
    } catch (failure) {
      pending.set(false);
      error.set(localizeAPIProblem(failure, t("manage.repositories.createFailed")));
      // The target's facts may have changed: review them again.
      void review();
    }
  }
  const next = () => {
    if (step() === 2) void review();
    step.set(step() + 1);
  };
  const canNext = () => (step() === 0 ? detailsValid() : step() === 1 ? Boolean(location()) : true);

  return (
    <Dialog
      open={props.open}
      title={t("manage.repositories.createTitle")}
      step={t("auth.bootstrap.stepCount", { current: step() + 1, total: 4 })}
      description={
        [
          t("manage.repositories.createWizard.detailsDescription"),
          t("manage.repositories.createWizard.locationDescription"),
          t("manage.repositories.createWizard.layoutDescription"),
          t("manage.repositories.createWizard.reviewDescription"),
        ][step()]
      }
      dismissible={!pending()}
      error={error() || undefined}
      onClose={close}
      footer={
        <View class="flex-row gap-2">
          {step() > 0 ? <Button variant="secondary" label={t("common.back")} disabled={pending()} onPress={() => step.set(step() - 1)} /> : null}
          {step() < 3 ? (
            <Button variant="primary" label={t("common.next")} disabled={!canNext()} onPress={next} />
          ) : (
            <Button
              variant="primary"
              label={t("manage.repositories.createSubmit")}
              pending={pending()}
              disabled={pending() || !assessment() || Boolean(assessment()?.problem) || (risks().length > 0 && !acknowledged())}
              onPress={() => void create()}
            />
          )}
        </View>
      }
    >
      <View class="gap-4">
        <Text role="header" accessibilityLevel={3} class="text-sm font-medium text-fg">
          {STEP_TITLES[step()]()}
        </Text>
        {step() === 0 ? (
          <View class="gap-3">
            <Field
              label={t("manage.repositories.createNameLabel")}
              hint={t("manage.repositories.createNameHint")}
              required
              disabled={pending()}
              value={name()}
              error={name().length > 0 && nameError() ? repositoryNameErrorMessage(nameError()!) : undefined}
              onChange={(value) => {
                name.set(value);
                if (!directoryEdited()) directory.set(value);
              }}
            />
            <Disclosure
              title={t("manage.repositories.createWizard.advancedFolder")}
              open={folderOpen() || (directory().length > 0 && directoryError() !== null)}
              onOpenChange={(open) => folderOpen.set(open)}
            >
              <Field
                label={t("manage.repositories.createDirectoryLabel")}
                hint={t("manage.repositories.createDirectoryHint")}
                required
                disabled={pending()}
                value={directory()}
                error={directory().length > 0 && directoryError() ? t("manage.repositories.createDirectoryRequired") : undefined}
                onChange={(value) => {
                  directoryEdited.set(true);
                  directory.set(value);
                }}
              />
            </Disclosure>
          </View>
        ) : step() === 1 ? (
          <RadioList
            label={t("manage.repositories.storageLocationLabel")}
            value={location() ?? ""}
            onChange={(value) => chosenLocation.set(value)}
            options={props.locations.map((group) => ({
              value: group.id,
              title: locationName(group),
              description: tn("manage.repositories.storageLocationRepositoryCount", group.repositories.length),
            }))}
          />
        ) : step() === 2 ? (
          <RadioList
            label={t("manage.repositories.storageStrategy.label")}
            value={strategy()}
            onChange={(value) => strategy.set(value as StorageStrategy)}
            options={STORAGE_STRATEGIES.map((value) => ({ value, title: strategyLabel(value), description: strategyDescription(value) }))}
          />
        ) : (
          <View class="gap-3">
            <DefinitionList
              labelWidth={128}
              items={[
                { label: t("manage.repositories.createNameLabel"), value: name() },
                { label: t("manage.repositories.createDirectoryLabel"), value: <Text class="font-mono text-xs text-fg">{directory()}</Text> },
                {
                  label: t("manage.repositories.storageLocationLabel"),
                  value: props.locations.find((group) => group.id === location()) ? locationName(props.locations.find((group) => group.id === location())!) : null,
                },
                { label: t("manage.repositories.storageStrategy.label"), value: strategyLabel(strategy()) },
              ]}
            />
            {assessing() ? (
              <View role="status" class="flex-row items-center gap-2">
                <Spinner size={16} label={t("manage.repositories.review.assessing")} />
                <Text class="text-sm text-fg-muted">{t("manage.repositories.review.assessing")}</Text>
              </View>
            ) : null}
            {assessment()?.problem ? <Alert tone="warning">{localizeProblemType(`https://lumilio.org/problems/${assessment()!.problem}`, t("manage.repositories.createFailed"))}</Alert> : null}
            {risks().length > 0 ? (
              <View class="gap-2 rounded-lg border border-border bg-bg-sunken p-3">
                {risks().map((risk) => (
                  <Text class="text-sm text-fg">{storageRiskLabel(risk)}</Text>
                ))}
                <Checkbox label={t("manage.repositories.createRiskConfirmationTitle")} checked={acknowledged()} disabled={pending()} onChange={(value) => acknowledged.set(value)} />
              </View>
            ) : null}
            {error() ? <Button size="sm" variant="secondary" leadingIcon="lucide/refresh-cw" label={t("manage.repositories.review.retry")} onPress={() => void review()} /> : null}
          </View>
        )}
      </View>
    </Dialog>
  );
}
