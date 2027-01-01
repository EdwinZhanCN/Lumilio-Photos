// Asks for a folder on the computer that runs the Server and follows the
// request to its end (web/'s NativeHostActionModal). In the desktop app of that
// computer the folder dialog opens at once, and cancelling it closes this
// dialog; from elsewhere the person there is asked first. What the Server finds
// wrong with the folder, a risk or an identity it already knows, is decided
// here either way.
import { cleanup, signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, Field, Spinner } from "lumilio-ui";
import { Checkbox } from "lumilio-ui/controls";
import { Dialog } from "lumilio-ui/overlays";
import { localizeAPIProblem, localizeProblemReference } from "../../../lib/problem";
import { toast } from "../../../lib/toast";
import { storageRiskLabel } from "../model";
import { atTheServer, cancelTask, readTask, requestFolder, requestKey, resolveTask, unfinishedTask, type NativeKind, type NativeRequest, type NativeResolution, type NativeTask } from "./native";

const POLL_MS = 1000;
const ENDED = new Set(["succeeded", "failed", "cancelled", "expired"]);

function words(kind: NativeKind): { title: string; purpose: string } {
  switch (kind) {
    case "authorize_storage_location":
      return { title: t("manage.repositories.hostAction.addLocation"), purpose: t("manage.repositories.hostAction.addPurpose") };
    case "locate_storage_location":
      return { title: t("manage.repositories.hostAction.locateLocation"), purpose: t("manage.repositories.hostAction.locateLocationPurpose") };
    case "locate_repository":
      return { title: t("manage.repositories.hostAction.locateRepository"), purpose: t("manage.repositories.hostAction.locateRepositoryPurpose") };
    case "open_repository":
      return { title: t("manage.repositories.hostAction.openRepository"), purpose: t("manage.repositories.hostAction.openPurpose") };
  }
}

function doneMessage(kind: NativeKind, name: string): string {
  switch (kind) {
    case "authorize_storage_location":
      return t("manage.repositories.hostAction.done.addLocation", { name });
    case "locate_storage_location":
      return t("manage.repositories.hostAction.done.locateLocation", { name });
    case "locate_repository":
      return t("manage.repositories.hostAction.done.locateRepository", { name });
    case "open_repository":
      return t("manage.repositories.hostAction.done.openRepository", { name });
  }
}

/** Whether both are stopped at the same question. */
const sameReview = (one: NativeTask | null, other: NativeTask) =>
  one?.status === "needs_decision" && other.status === "needs_decision" && JSON.stringify(one.result?.conflict) === JSON.stringify(other.result?.conflict);

export function NativeTaskDialog(props: { request: NativeRequest; onClose: () => void; onDone: () => void }) {
  const request = props.request;
  const here = atTheServer();
  const task = signal<NativeTask | null>(null);
  const name = signal("");
  const error = signal("");
  const busy = signal(false);
  const agreed = signal(false);
  // The last look at the task got no answer.
  const lost = signal(false);
  let key = requestKey();
  let timer: ReturnType<typeof setTimeout> | undefined;
  let closed = false;
  cleanup(() => {
    closed = true;
    clearTimeout(timer);
  });

  function follow(next: NativeTask) {
    if (closed) return;
    clearTimeout(timer);
    // What was agreed to is this review's, not the next one's.
    if (!sameReview(task(), next)) agreed.set(false);
    task.set(next);
    if (next.status === "succeeded") {
      toast(doneMessage(request.kind, next.result?.name ?? ""), { tone: "success" });
      return props.onDone();
    }
    // Cancelling the folder dialog was the answer: there is nothing to say.
    if (next.status === "cancelled" && here) return props.onClose();
    // A review too: it expires, and it can be answered in another window.
    if (!ENDED.has(next.status)) timer = setTimeout(() => void poll(next.id), POLL_MS);
  }
  async function poll(id: string) {
    const found = await readTask(id).catch(() => null);
    if (closed) return;
    lost.set(found === null);
    // What is under way here brings its own answer.
    if (found && !busy()) follow(found);
    else timer = setTimeout(() => void poll(id), POLL_MS);
  }
  async function send() {
    if (busy()) return;
    busy.set(true);
    error.set("");
    try {
      follow(await requestFolder(key, request, name().trim()));
    } catch (reason) {
      error.set(localizeAPIProblem(reason, t("manage.repositories.hostAction.createFailed")));
    } finally {
      busy.set(false);
    }
  }
  async function resolve(resolution: NativeResolution, risks?: readonly string[]) {
    const current = task();
    if (busy() || !current) return;
    busy.set(true);
    error.set("");
    try {
      follow(await resolveTask(current.id, resolution, risks));
    } catch (reason) {
      // The Server also refuses a decision whose folder then failed, or needs
      // another one: the task says which.
      const found = await readTask(current.id).catch(() => null);
      if (found) follow(found);
      if (!found || sameReview(current, found)) error.set(localizeAPIProblem(reason, t("manage.repositories.hostAction.resolveFailed")));
    } finally {
      busy.set(false);
    }
  }
  async function dismiss() {
    const current = task();
    if (!current || ENDED.has(current.status) || (current.status === "running" && lost())) return props.onClose();
    busy.set(true);
    try {
      await cancelTask(current.id);
      props.onClose();
    } catch (reason) {
      const found = await readTask(current.id).catch(() => null);
      // It went on meanwhile: show how it goes.
      if (found && (found.status === "running" || ENDED.has(found.status))) follow(found);
      else {
        toast(localizeAPIProblem(reason, t("manage.repositories.hostAction.cancelFailed")), { tone: "danger" });
        props.onClose();
      }
    } finally {
      busy.set(false);
    }
  }

  // No form at the Server's computer: the folder dialog is the whole of it.
  if (here) void Promise.resolve().then(send);
  else
    void unfinishedTask(request).then(
      (left) => left && !task() && !busy() && follow(left),
      () => null,
    );

  const status = () => task()?.status ?? "new";
  const conflict = () => task()?.result?.conflict;
  const risks = () => (conflict()?.type === "storage_risk" ? (conflict()?.risk_warnings ?? []) : []);
  const allows = (resolution: NativeResolution) => conflict()?.allowed_resolutions?.includes(resolution) === true;
  const stage = (): "form" | "waiting" | "working" | "risk" | "identity" | "ended" => {
    switch (status()) {
      case "new":
        return here && !error() ? "waiting" : "form";
      case "pending":
        return "waiting";
      case "running":
        return "working";
      case "needs_decision":
        return conflict()?.type === "storage_risk" ? "risk" : "identity";
      default:
        return "ended";
    }
  };
  // While the Server works on the folder there is nothing left to cancel.
  const closable = () => !busy() && (stage() !== "working" || lost());
  const ending = () => {
    const current = task();
    if (current?.status === "expired") return t("manage.repositories.hostAction.expired");
    if (current?.status === "cancelled") return t("manage.repositories.hostAction.cancelled");
    return localizeProblemReference(current?.problem ? { ...current.problem, ...current.refusal } : undefined, t("manage.repositories.hostAction.ended"));
  };
  const restart = () => {
    key = requestKey();
    task.set(null);
    if (here) void send();
  };

  return (
    <Dialog
      open
      size="md"
      dismissible={closable()}
      title={words(request.kind).title}
      description={words(request.kind).purpose}
      error={error() || undefined}
      onClose={() => void dismiss()}
      footer={
        <>
          <Button variant="secondary" label={stage() === "ended" ? t("common.close") : t("common.cancel")} disabled={!closable()} onPress={() => void dismiss()} />
          {stage() === "form" ? (
            <Button variant="primary" label={here ? t("common.retry") : t("manage.repositories.hostAction.send")} pending={busy()} onPress={() => void send()} />
          ) : stage() === "risk" ? (
            <Button variant="primary" label={t("manage.repositories.hostAction.confirmRisk")} pending={busy()} disabled={!agreed()} onPress={() => void resolve("confirm_risk", risks())} />
          ) : stage() === "identity" ? (
            <>
              <If when={allows("update_location")}>
                <Button label={t("manage.repositories.hostAction.updateLocation")} disabled={busy()} onPress={() => void resolve("update_location")} />
              </If>
              <If when={allows("add_separate")}>
                <Button variant="primary" label={t("manage.repositories.hostAction.addSeparate")} disabled={busy() || !agreed()} onPress={() => void resolve("add_separate")} />
              </If>
            </>
          ) : stage() === "ended" ? (
            <Button variant="primary" label={here ? t("common.retry") : t("manage.repositories.hostAction.sendAgain")} onPress={restart} />
          ) : null}
        </>
      }
    >
      {stage() === "form" ? (
        here ? null : (
          <View class="gap-3">
            <If when={request.kind === "authorize_storage_location"}>
              <Field
                label={t("manage.repositories.hostAction.locationName")}
                placeholder={t("manage.repositories.hostAction.locationNamePlaceholder")}
                value={name()}
                autoFocus
                onChange={(value) => {
                  name.set(value);
                  key = requestKey(); // another request
                }}
                onSubmit={() => void send()}
              />
            </If>
            <Text class="text-sm text-fg-muted">{t("manage.repositories.hostAction.desktopApproval")}</Text>
          </View>
        )
      ) : stage() === "waiting" || stage() === "working" ? (
        <View role="status" class="flex-row items-center gap-2">
          <Spinner size={16} label={stage() === "working" ? t("manage.repositories.hostAction.working") : t("manage.repositories.hostAction.waiting")} />
          <Text class="min-w-0 flex-1 text-sm text-fg-muted">
            {stage() === "working" ? t("manage.repositories.hostAction.working") : here ? t("manage.repositories.hostAction.waitingHere") : t("manage.repositories.hostAction.waitingHint")}
          </Text>
        </View>
      ) : stage() === "risk" ? (
        <View class="gap-3">
          <Text class="text-sm text-fg-muted">{t("manage.repositories.hostAction.riskHint")}</Text>
          <View class="gap-2 rounded-lg border border-border bg-bg-sunken p-3">
            {risks().map((risk) => (
              <Text class="text-sm text-fg">{storageRiskLabel(risk)}</Text>
            ))}
            <Checkbox label={t("manage.repositories.createRiskConfirmationTitle")} checked={agreed()} disabled={busy()} onChange={(value) => agreed.set(value)} />
          </View>
        </View>
      ) : stage() === "identity" ? (
        <View class="gap-3">
          <Alert tone="warning" title={t("manage.repositories.hostAction.identityConflict")}>
            {t("manage.repositories.hostAction.identityConflictHint")}
          </Alert>
          <If when={allows("add_separate")}>
            <Checkbox label={t("manage.repositories.hostAction.copyConfirmation")} checked={agreed()} disabled={busy()} onChange={(value) => agreed.set(value)} />
          </If>
        </View>
      ) : (
        <View class="gap-3">
          <Alert tone={status() === "failed" ? "danger" : "neutral"}>{ending()}</Alert>
          <If when={status() === "failed" && request.kind === "open_repository"}>
            <Text class="text-sm text-fg-muted">{t("manage.repositories.hostAction.openFailedHint")}</Text>
          </If>
        </View>
      )}
    </Dialog>
  );
}
