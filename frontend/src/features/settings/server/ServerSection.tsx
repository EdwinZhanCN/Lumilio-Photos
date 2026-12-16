// web/'s Server settings: the unencrypted-connection warning, the health check
// interval (this app's preference; the sidebar's status line polls with it),
// reverse geocoding (a draft saved to the Server's settings), backups, and the
// Server's runtime configuration (read only; changed in TOML).
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import type { components } from "lumilio-api";
import { Alert, Button, Field, Heading } from "lumilio-ui";
import { Select, Slider } from "lumilio-ui/controls";
import { DEFAULT_HEALTH_CHECK_MS, healthCheckIntervalMs, setHealthCheckInterval } from "../../../lib/preferences";
import { localizeAPIProblem } from "../../../lib/problem";
import { api } from "../../../lib/session";
import { toast } from "../../../lib/toast";
import { BackupSection } from "./BackupSection";

type Runtime = components["schemas"]["RuntimeInfoDTO"];
type Capabilities = { current_origin?: string; passkey_available?: boolean; insecure_transport?: boolean };
type Geocoding = { provider: "disabled" | "nominatim"; nominatim_endpoint: string; language: string; user_agent: string };

function GeocodingSection() {
  const draft = signal<Geocoding | null>(null);
  const server = signal("");
  const failed = signal(false);
  const saveError = signal("");
  const saving = signal(false);
  const load = () =>
    void api.GET("/api/v1/settings/system", {}).then(
      ({ data }) => {
        const geocoding = (data as { geocoding?: Partial<Geocoding> } | undefined)?.geocoding;
        if (!geocoding) return failed.set(true);
        const next: Geocoding = {
          provider: geocoding.provider === "nominatim" ? "nominatim" : "disabled",
          nominatim_endpoint: geocoding.nominatim_endpoint ?? "",
          language: geocoding.language ?? "",
          user_agent: geocoding.user_agent ?? "",
        };
        draft.set(next);
        server.set(JSON.stringify(next));
        failed.set(false);
      },
      () => failed.set(true),
    );
  load();
  const set = <K extends keyof Geocoding>(key: K, value: Geocoding[K]) => draft.set({ ...draft()!, [key]: value });
  const dirty = () => draft() !== null && JSON.stringify(draft()) !== server();
  async function save() {
    saving.set(true);
    saveError.set("");
    try {
      const { error, response } = await api.PATCH("/api/v1/settings/system", { body: { geocoding: draft()! } as never });
      if (!response.ok) throw error;
      toast(t("settings.section.saved"), { tone: "success" });
      load();
    } catch (error) {
      saveError.set(localizeAPIProblem(error, t("settings.section.saveFailed")));
    } finally {
      saving.set(false);
    }
  }
  return (
    <View role="group" accessibilityLabel={t("settings.serverSettings.geocoding.title")} class="gap-3">
      <View class="gap-0.5">
        <Heading level={2}>{t("settings.serverSettings.geocoding.title")}</Heading>
        <Text class="text-xs text-fg-muted">{t("settings.serverSettings.geocoding.description")}</Text>
      </View>
      {failed() ? (
        <Alert tone="warning">{t("settings.serverSettings.geocoding.loadError")}</Alert>
      ) : draft() === null ? (
        <Text class="text-sm text-fg-muted">{t("common.loading")}</Text>
      ) : (
        <View class="w-96 gap-3">
          {saveError() ? <Alert tone="danger">{saveError()}</Alert> : null}
          <Select
            label={t("settings.serverSettings.geocoding.providerLabel")}
            value={draft()!.provider}
            onChange={(value) => set("provider", value === "nominatim" ? "nominatim" : "disabled")}
            options={[
              { value: "disabled", title: t("settings.serverSettings.geocoding.providers.disabled") },
              { value: "nominatim", title: t("settings.serverSettings.geocoding.providers.nominatim") },
            ]}
          />
          <Text class="text-xs text-fg-muted">{t("settings.serverSettings.geocoding.providerDescription")}</Text>
          <Field label={t("settings.serverSettings.geocoding.endpointLabel")} hint={t("settings.serverSettings.geocoding.endpointDescription")} value={draft()!.nominatim_endpoint} onChange={(value) => set("nominatim_endpoint", value)} />
          <Field label={t("settings.serverSettings.geocoding.languageLabel")} hint={t("settings.serverSettings.geocoding.languageDescription")} value={draft()!.language} onChange={(value) => set("language", value)} />
          <Field label={t("settings.serverSettings.geocoding.userAgentLabel")} hint={t("settings.serverSettings.geocoding.userAgentDescription")} value={draft()!.user_agent} onChange={(value) => set("user_agent", value)} />
          <View class="flex-row items-center gap-2">
            <Text class="flex-1 text-xs text-fg-muted">{dirty() ? t("settings.section.unsaved") : ""}</Text>
            <Button size="sm" variant="ghost" label={t("settings.section.reset")} disabled={!dirty() || saving()} onPress={() => draft.set(JSON.parse(server()))} />
            <Button size="sm" variant="primary" label={t("settings.section.save")} disabled={!dirty() || saving()} onPress={() => void save()} />
          </View>
        </View>
      )}
    </View>
  );
}

export function ServerSection() {
  const runtime = signal<Runtime | null>(null);
  const runtimeFailed = signal(false);
  const capabilities = signal<Capabilities | null>(null);
  const loadRuntime = () =>
    void api.GET("/api/v1/settings/runtime-info", {}).then(
      ({ data }) => (data ? (runtime.set(data as Runtime), runtimeFailed.set(false)) : runtimeFailed.set(true)),
      () => runtimeFailed.set(true),
    );
  loadRuntime();
  void api.GET("/api/v1/auth/browser-capabilities", {}).then(({ data }) => capabilities.set((data as Capabilities | undefined) ?? null), () => null);
  const yesNo = (value?: boolean) => (value === undefined ? undefined : value ? t("settings.serverSettings.booleanValues.true") : t("settings.serverSettings.booleanValues.false"));
  const fields = (): { label: string; value: string | number | undefined }[] => {
    const r = runtime() as (Runtime & Record<string, string | number | boolean | undefined>) | null;
    if (!r) return [];
    return [
      { label: t("settings.serverSettings.runtimeFields.environment"), value: r.environment as string },
      { label: t("settings.serverSettings.runtimeFields.server_listen"), value: r.server_listen as string },
      { label: t("settings.serverSettings.runtimeFields.tls_mode"), value: r.tls_mode as string },
      { label: t("settings.serverSettings.runtimeFields.passkey_enabled"), value: yesNo(r.passkey_enabled as boolean | undefined) },
      { label: t("settings.serverSettings.runtimeFields.acme_certificate_hostname"), value: r.acme_certificate_hostname as string | undefined },
      { label: t("settings.serverSettings.runtimeFields.acme_certificate_status"), value: r.acme_certificate_status as string | undefined },
      { label: t("settings.serverSettings.runtimeFields.acme_certificate_expires_at"), value: r.acme_certificate_expires_at as string | undefined },
      { label: t("settings.serverSettings.runtimeFields.acme_last_managed_at"), value: r.acme_last_managed_at as string | undefined },
      { label: t("settings.serverSettings.runtimeFields.current_browser_origin"), value: capabilities()?.current_origin },
      { label: t("settings.serverSettings.runtimeFields.passkey_available"), value: yesNo(capabilities()?.passkey_available) },
      { label: t("settings.serverSettings.runtimeFields.storage_location"), value: r.storage_location as string | undefined },
      { label: t("settings.serverSettings.runtimeFields.hardware_accel"), value: r.hardware_accel as string | undefined },
      { label: t("settings.serverSettings.runtimeFields.repository_scan_interval_seconds"), value: r.repository_scan_interval_seconds as number | undefined },
      { label: t("settings.serverSettings.runtimeFields.log_level"), value: r.log_level as string | undefined },
      { label: t("settings.serverSettings.runtimeFields.lumen_discovery_enabled"), value: yesNo(r.lumen_discovery_enabled as boolean | undefined) },
    ];
  };
  const seconds = () => healthCheckIntervalMs() / 1000;
  return (
    <View class="gap-8">
      <Heading level={1}>{t("settings.nav.server")}</Heading>
      {capabilities()?.insecure_transport ? (
        <Alert tone="warning" title={t("auth.browserSecurity.insecureTitle")}>
          {t("auth.browserSecurity.insecureBody")}
        </Alert>
      ) : null}
      <View role="group" accessibilityLabel={t("settings.serverSettings.healthCheckInterval")} class="gap-3">
        <View class="gap-0.5">
          <Heading level={2}>{t("settings.serverSettings.healthCheckInterval")}</Heading>
          <Text class="text-xs text-fg-muted">{t("settings.serverSettings.healthCheckDescription")}</Text>
        </View>
        <View class="flex-row items-center gap-3">
          <View class="w-40">
            <Slider label={t("settings.serverSettings.healthCheckInterval")} min={1} max={50} step={0.5} value={seconds()} onChange={(value) => void setHealthCheckInterval(value * 1000)} />
          </View>
          <Text class="w-16 text-right font-mono text-sm text-fg">{`${seconds().toFixed(1)} s`}</Text>
          <Button size="sm" variant="ghost" label={t("settings.serverSettings.reset")} disabled={healthCheckIntervalMs() === DEFAULT_HEALTH_CHECK_MS} onPress={() => void setHealthCheckInterval(DEFAULT_HEALTH_CHECK_MS)} />
        </View>
      </View>
      <GeocodingSection />
      <BackupSection />
      <View class="gap-3">
        <View class="gap-0.5">
          <Heading level={2}>{t("settings.serverSettings.runtimeInfoTitle")}</Heading>
          <Text class="text-xs text-fg-muted">{t("settings.serverSettings.runtimeInfoDescription")}</Text>
        </View>
        {runtimeFailed() ? (
          <Alert tone="warning">{t("settings.serverSettings.runtimeInfoLoadError")}</Alert>
        ) : runtime() === null ? (
          <Text class="text-sm text-fg-muted">{t("common.loading")}</Text>
        ) : (
          // A labelled list: nsh offers no dl/dt/dd elements.
          <View web={{ element: "ul" }} accessibilityLabel={t("settings.serverSettings.runtimeInfoTitle")}>
            {fields().map((field) => (
              <View web={{ element: "li" }} class="flex-row gap-4 border-t border-border py-2">
                <Text class="w-60 text-sm text-fg-muted">{field.label}</Text>
                <View selectable class="min-w-0 flex-1">
                  <Text class="font-mono text-sm text-fg">{field.value === undefined || field.value === "" ? "—" : String(field.value)}</Text>
                </View>
              </View>
            ))}
          </View>
        )}
      </View>
    </View>
  );
}
