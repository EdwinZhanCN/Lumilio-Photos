// Settings → Server: the Server on the administrator's own tailnet. The switch
// is a system setting; what is left to do before the Server answers there (a
// sign-in, an approval, certificates) is its Tailscale status, followed while
// the switch is on. A Server that says it cannot do it shows no section.
import { effect, signal, View } from "nsh";
import { t } from "nsh/i18n";
import type { components } from "lumilio-api";
import { Alert, Button } from "lumilio-ui";
import { Switch } from "lumilio-ui/controls";
import { ConfirmDialog } from "lumilio-ui/overlays";
import { Section } from "../../../components/page";
import { Group, Row } from "../../../components/ledger";
import { localizeAPIProblem } from "../../../lib/problem";
import { api } from "../../../lib/session";
import { copyText } from "../../../platform/clipboard";
import { openExternal } from "../../../platform/download";
import { savedFlag } from "../SaveBar";

type Status = components["schemas"]["TailscaleStatusDTO"];

/** Tailscale's page for MagicDNS and HTTPS certificates. */
const DNS_SETTINGS = "https://login.tailscale.com/admin/dns";
/** Tailscale's list of devices, where one is approved. */
const DEVICES = "https://login.tailscale.com/admin/machines";

/** How long until the status is read again: soon while somebody waits for it. */
const pollMs = (state: Status["state"] | undefined) => (state === "on" || state === "failed" ? 15_000 : 2_000);

/** The part of a sign-in, approval or certificate page a row opens. */
const page = (status: Status): string | undefined =>
  status.state === "needs_sign_in" ? status.sign_in_url : status.state === "needs_approval" ? DEVICES : status.state === "needs_https" ? DNS_SETTINGS : undefined;

export function TailscaleSection(props: { currentOrigin?: string }) {
  const available = signal(false);
  const enabled = signal<boolean | null>(null);
  const status = signal<Status | null>(null);
  const loadFailed = signal(false);
  const saving = signal(false);
  const error = signal("");
  const copied = savedFlag();
  const confirming = signal(false);

  async function load() {
    try {
      const { data: capabilities } = await api.GET("/api/v1/capabilities", {});
      if (!capabilities) return loadFailed.set(true);
      available.set(capabilities.tailscale?.available === true);
      if (!available()) return loadFailed.set(false);
      const { data } = await api.GET("/api/v1/settings/system", {});
      if (data?.tailscale) enabled.set(data.tailscale.enabled);
      loadFailed.set(!data?.tailscale);
    } catch {
      loadFailed.set(true);
    }
  }
  void load();

  effect(() => {
    if (!enabled()) return;
    let stopped = false;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const poll = async () => {
      const { data } = await api.GET("/api/v1/settings/tailscale", {}).catch(() => ({ data: undefined }));
      if (stopped) return;
      if (data) status.set(data);
      // Just switched on, or switched off by somebody else.
      if (data?.state === "off") void load();
      timer = setTimeout(() => void poll(), pollMs(data?.state));
    };
    void poll();
    return () => {
      stopped = true;
      clearTimeout(timer);
      status.set(null);
    };
  });

  async function save(next: boolean) {
    saving.set(true);
    error.set("");
    try {
      const { data, error: problem } = await api.PATCH("/api/v1/settings/system", { body: { tailscale: { enabled: next } } });
      if (!data) throw problem;
      enabled.set(data.tailscale.enabled);
    } catch (failure) {
      error.set(localizeAPIProblem(failure, t("settings.section.saveFailed")));
    } finally {
      saving.set(false);
    }
  }
  // Switched off at its own address, this page loses the Server. While either
  // address is unknown, they may be the same.
  const mayBeHere = () => {
    const origin = props.currentOrigin;
    return origin === undefined || (origin.endsWith(".ts.net") && (status()?.url ?? origin) === origin);
  };
  const change = (next: boolean) => (!next && mayBeHere() ? confirming.set(true) : void save(next));

  const label = () => t("settings.serverSettings.tailscale.label");
  const sentence = () => {
    switch (status()?.state) {
      case "needs_sign_in":
        return t("settings.serverSettings.tailscale.needsSignIn");
      case "needs_approval":
        return t("settings.serverSettings.tailscale.needsApproval");
      case "needs_https":
        return t("settings.serverSettings.tailscale.needsHttps");
      case "on":
        return t("settings.serverSettings.tailscale.on");
      case "failed":
        return t("settings.serverSettings.tailscale.failed");
      default:
        return t("settings.serverSettings.tailscale.starting");
    }
  };
  const open = () => {
    const url = status() && page(status()!);
    if (url) void openExternal(url).catch(() => error.set(t("settings.serverSettings.tailscale.openFailed")));
  };
  const copy = () =>
    void copyText(status()!.url!)
      .catch(() => false)
      .then((done) => (done ? copied.flash() : error.set(t("common.copyFailed"))));
  return (
    <If when={available() || loadFailed()}>
      <Section label={t("settings.serverSettings.tailscale.title")} description={t("settings.serverSettings.tailscale.description")}>
        <View class="gap-3">
          <Group>
            <Row
              name={label()}
              description={t("settings.serverSettings.tailscale.hint")}
              action={<Switch hideLabel label={label()} checked={enabled() ?? false} disabled={enabled() === null || saving()} onChange={change} />}
            />
            <If when={enabled()}>
              <View role="status" accessibilityLiveRegion="polite">
                <Row
                  sentence
                  name={sentence()}
                  mono={status()?.url}
                  action={
                    status()?.url ? (
                      <Button size="sm" label={copied.saved() ? t("common.copied") : t("settings.serverSettings.tailscale.copy")} onPress={copy} />
                    ) : status() && page(status()!) ? (
                      <Button
                        size="sm"
                        variant={status()!.state === "needs_sign_in" ? "primary" : "secondary"}
                        label={status()!.state === "needs_sign_in" ? t("settings.serverSettings.tailscale.signIn") : t("settings.serverSettings.tailscale.openConsole")}
                        onPress={open}
                      />
                    ) : null
                  }
                />
              </View>
            </If>
          </Group>
          <If when={loadFailed()}>
            <Alert tone="warning" action={<Button size="sm" label={t("common.retry")} onPress={() => void load()} />}>
              {t("settings.serverSettings.tailscale.loadError")}
            </Alert>
          </If>
          <If when={error()}>
            <Alert tone="danger">{error()}</Alert>
          </If>
        </View>
      </Section>
      <ConfirmDialog
        open={confirming()}
        destructive
        title={t("settings.serverSettings.tailscale.confirmOff")}
        description={t("settings.serverSettings.tailscale.confirmOffBody")}
        confirmLabel={t("settings.serverSettings.tailscale.confirmOffAction")}
        cancelLabel={t("common.cancel")}
        onConfirm={() => save(false)}
        onClose={() => confirming.set(false)}
      />
    </If>
  );
}
