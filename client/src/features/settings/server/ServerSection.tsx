// Settings, Server (mirrors web/src/features/settings/flows/server/), a
// LedgerPage of Sections: the unencrypted-connection warning, the health check
// interval (this app's preference; the sidebar's status line polls with it),
// the Server on a tailnet, reverse geocoding (a draft saved to the Server's settings), backups, and the
// Server's runtime configuration (read only; changed in TOML).
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import type { components } from "lumilio-api";
import { Alert, Button, Field, Skeleton } from "lumilio-ui";
import { LedgerPage, PageHeader, Section } from "../../../components/page";
import { DefinitionList, Group, Row } from "../../../components/ledger";
import { SaveBar, savedFlag } from "../SaveBar";
import { Select, Slider } from "lumilio-ui/controls";
import { DEFAULT_HEALTH_CHECK_MS, healthCheckIntervalMs, setHealthCheckInterval } from "../../../lib/preferences";
import { localizeAPIProblem } from "../../../lib/problem";
import { api } from "../../../lib/session";
import { BackupSection } from "./BackupSection";
import { TailscaleSection } from "./TailscaleSection";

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
  const justSaved = savedFlag();
  const set = <K extends keyof Geocoding>(key: K, value: Geocoding[K]) => {
    justSaved.clear();
    draft.set({ ...draft()!, [key]: value });
  };
  const dirty = () => draft() !== null && JSON.stringify(draft()) !== server();
  async function save() {
    if (!dirty() || saving()) return;
    saving.set(true);
    saveError.set("");
    try {
      const { error, response } = await api.PATCH("/api/v1/settings/system", { body: { geocoding: draft()! } as never });
      if (!response.ok) throw error;
      // The draft is what the Server now holds; the reload confirms it.
      server.set(JSON.stringify(draft()));
      justSaved.flash();
      load();
    } catch (error) {
      saveError.set(localizeAPIProblem(error, t("settings.section.saveFailed")));
    } finally {
      saving.set(false);
    }
  }
  const providerLabel = () => t("settings.serverSettings.geocoding.providerLabel");
  const endpointLabel = () => t("settings.serverSettings.geocoding.endpointLabel");
  const languageLabel = () => t("settings.serverSettings.geocoding.languageLabel");
  const userAgentLabel = () => t("settings.serverSettings.geocoding.userAgentLabel");
  return (
    <Section label={t("settings.serverSettings.geocoding.title")} description={t("settings.serverSettings.geocoding.description")}>
      <If
        when={!failed()}
        else={
          <Alert tone="warning" action={<Button size="sm" label={t("common.retry")} onPress={load} />}>
            {t("settings.serverSettings.geocoding.loadError")}
          </Alert>
        }
      >
        <If
          when={draft()}
          else={
            <View accessibilityState={{ busy: true }} class="gap-2">
              <Skeleton height={44} />
              <Skeleton height={44} />
            </View>
          }
        >
          {(current) => (
            <View class="gap-3">
              <Group>
                <Row
                  icon="places"
                  name={providerLabel()}
                  description={t("settings.serverSettings.geocoding.providerDescription")}
                  action={
                    <View class="w-40">
                      <Select
                        label={providerLabel()}
                        disabled={saving()}
                        value={current().provider}
                        onChange={(value) => set("provider", value === "nominatim" ? "nominatim" : "disabled")}
                        options={[
                          { value: "disabled", title: t("settings.serverSettings.geocoding.providers.disabled") },
                          { value: "nominatim", title: t("settings.serverSettings.geocoding.providers.nominatim") },
                        ]}
                      />
                    </View>
                  }
                />
                <Row
                  name={endpointLabel()}
                  description={t("settings.serverSettings.geocoding.endpointDescription")}
                  action={
                    <View class="w-64">
                      <Field
                        size="sm"
                        hideLabel
                        label={endpointLabel()}
                        maxLength={2048}
                        autoComplete="off"
                        disabled={saving()}
                        value={current().nominatim_endpoint}
                        onChange={(value) => set("nominatim_endpoint", value)}
                      />
                    </View>
                  }
                />
                <Row
                  name={languageLabel()}
                  description={t("settings.serverSettings.geocoding.languageDescription")}
                  action={
                    <View class="w-28">
                      <Field
                        size="sm"
                        hideLabel
                        label={languageLabel()}
                        maxLength={64}
                        autoComplete="off"
                        disabled={saving()}
                        value={current().language}
                        onChange={(value) => set("language", value)}
                      />
                    </View>
                  }
                />
                <Row
                  name={userAgentLabel()}
                  description={t("settings.serverSettings.geocoding.userAgentDescription")}
                  action={
                    <View class="w-64">
                      <Field
                        size="sm"
                        hideLabel
                        label={userAgentLabel()}
                        maxLength={512}
                        autoComplete="off"
                        disabled={saving()}
                        value={current().user_agent}
                        onChange={(value) => set("user_agent", value)}
                      />
                    </View>
                  }
                />
              </Group>
              <SaveBar
                dirty={dirty()}
                saving={saving()}
                saved={justSaved.saved()}
                localizedError={saveError() || null}
                canSave={dirty() && !saving()}
                onSave={() => void save()}
                onReset={() => {
                  justSaved.clear();
                  draft.set(JSON.parse(server()));
                }}
              />
            </View>
          )}
        </If>
      </If>
    </Section>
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
  void api.GET("/api/v1/auth/browser-capabilities", {}).then(
    ({ data }) => capabilities.set((data as Capabilities | undefined) ?? null),
    () => null,
  );
  const yesNo = (value?: boolean) => (value === undefined ? undefined : value ? t("settings.serverSettings.booleanValues.true") : t("settings.serverSettings.booleanValues.false"));
  const fields = (): { label: string; value: string | number | undefined }[] => {
    const r = runtime() as (Runtime & Record<string, string | number | boolean | undefined>) | null;
    if (!r) return [];
    return [
      { label: t("settings.serverSettings.runtimeFields.environment"), value: r.environment as string },
      { label: t("settings.serverSettings.runtimeFields.server_listen"), value: r.server_listen as string },
      { label: t("settings.serverSettings.runtimeFields.passkey_enabled"), value: yesNo(r.passkey_enabled as boolean | undefined) },
      { label: t("settings.serverSettings.runtimeFields.current_browser_origin"), value: capabilities()?.current_origin },
      { label: t("settings.serverSettings.runtimeFields.passkey_available"), value: yesNo(capabilities()?.passkey_available) },
      { label: t("settings.serverSettings.runtimeFields.storage_location"), value: r.storage_location as string | undefined },
      { label: t("settings.serverSettings.runtimeFields.hardware_accel"), value: r.hardware_accel as string | undefined },
      { label: t("settings.serverSettings.runtimeFields.repository_scan_interval_seconds"), value: r.repository_scan_interval_seconds as number | undefined },
      { label: t("settings.serverSettings.runtimeFields.log_level"), value: r.log_level as string | undefined },
      { label: t("settings.serverSettings.runtimeFields.lumen_discovery_enabled"), value: yesNo(r.lumen_discovery_enabled as boolean | undefined) },
    ];
  };
  const draftSeconds = signal<number | null>(null);
  const seconds = () => draftSeconds() ?? healthCheckIntervalMs() / 1000;
  const intervalLabel = () => t("settings.serverSettings.healthCheckInterval");
  return (
    <LedgerPage header={<PageHeader title={t("settings.nav.server")} />}>
      <If when={capabilities()?.insecure_transport}>
        <Alert tone="warning" title={t("auth.browserSecurity.insecureTitle")}>
          {t("auth.browserSecurity.insecureBody")}
        </Alert>
      </If>
      <Section label={intervalLabel()} description={t("settings.serverSettings.healthCheckDescription")}>
        <Group>
          <Row
            name={intervalLabel()}
            action={
              <>
                <View class="w-40">
                  <Slider
                    label={intervalLabel()}
                    min={1}
                    max={50}
                    step={0.5}
                    value={seconds()}
                    onChange={(value) => draftSeconds.set(Math.min(50, Math.max(1, value)))}
                    onChangeEnd={(value) => {
                      const clamped = Math.min(50, Math.max(1, value));
                      draftSeconds.set(null);
                      void setHealthCheckInterval(clamped * 1000);
                    }}
                  />
                </View>
                <Text class="w-16 text-right font-mono tabular-nums text-xs text-fg">{`${seconds().toFixed(1)} s`}</Text>
                <Button
                  size="sm"
                  variant="ghost"
                  label={t("settings.serverSettings.reset")}
                  disabled={healthCheckIntervalMs() === DEFAULT_HEALTH_CHECK_MS && draftSeconds() === null}
                  onPress={() => {
                    draftSeconds.set(null);
                    void setHealthCheckInterval(DEFAULT_HEALTH_CHECK_MS);
                  }}
                />
              </>
            }
          />
        </Group>
      </Section>
      <TailscaleSection currentOrigin={capabilities()?.current_origin} />
      <GeocodingSection />
      <BackupSection />
      <Section label={t("settings.serverSettings.runtimeInfoTitle")} description={t("settings.serverSettings.runtimeInfoDescription")}>
        <If
          when={!runtimeFailed()}
          else={
            <Alert tone="warning" action={<Button size="sm" label={t("common.retry")} onPress={loadRuntime} />}>
              {t("settings.serverSettings.runtimeInfoLoadError")}
            </Alert>
          }
        >
          <If when={runtime()} else={<Text class="text-sm text-fg-muted">{t("common.loading")}</Text>}>
            <DefinitionList
              label={t("settings.serverSettings.runtimeInfoTitle")}
              labelWidth={240}
              items={fields().map(({ label, value }) => ({
                label,
                value: value === undefined || value === "" ? null : <Text class="font-mono text-xs text-fg">{String(value)}</Text>,
              }))}
            />
          </If>
        </If>
      </Section>
    </LedgerPage>
  );
}
