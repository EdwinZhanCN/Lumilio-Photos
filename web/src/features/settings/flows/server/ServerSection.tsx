import { Alert, Button, Slider } from "@lumilio/ui";
import { LedgerPage, PageHeader, Section } from "@/components/page";
import { DefinitionList, Group, Row } from "@/components/ledger";
import { useBrowserCapabilities } from "@/features/auth";
import { useI18n } from "@/lib/i18n.tsx";
import { useRuntimeInfo } from "../../api/useRuntimeInfo";
import { useDebouncedPreference } from "../../state/preferences";
import BackupSection from "./BackupSection";
import GeocodingSection from "./GeocodingSection";

const DEFAULT_HEALTH_CHECK_SECONDS = 5;

/** Settings, Server: how the app watches the server, optional services, backups, and runtime facts. */
export default function ServerSection() {
  const { t } = useI18n();
  const [healthCheckIntervalMs, setHealthCheckIntervalMs] =
    useDebouncedPreference("healthCheckIntervalMs");
  const runtimeQuery = useRuntimeInfo();
  const browserCapabilities = useBrowserCapabilities();
  const runtime = runtimeQuery.data;

  const seconds = healthCheckIntervalMs / 1000;
  const setSeconds = (next: number) =>
    setHealthCheckIntervalMs(Math.min(50, Math.max(1, next)) * 1000);

  const yesNo = (value: boolean | undefined) =>
    value
      ? t("settings.serverSettings.booleanValues.true", "Yes")
      : t("settings.serverSettings.booleanValues.false", "No");

  const runtimeFields: ReadonlyArray<{ label: string; value: string | number | undefined }> =
    runtime
      ? [
          {
            label: t("settings.serverSettings.runtimeFields.environment", "Environment"),
            value: runtime.environment,
          },
          {
            label: t("settings.serverSettings.runtimeFields.server_listen", "Listen address"),
            value: runtime.server_listen,
          },
          {
            label: t("settings.serverSettings.runtimeFields.tls_mode", "TLS mode"),
            value: runtime.tls_mode,
          },
          {
            label: t("settings.serverSettings.runtimeFields.passkey_enabled", "Passkeys enabled"),
            value: yesNo(runtime.passkey_enabled),
          },
          {
            label: t(
              "settings.serverSettings.runtimeFields.acme_certificate_hostname",
              "Certificate hostname",
            ),
            value: runtime.acme_certificate_hostname,
          },
          {
            label: t(
              "settings.serverSettings.runtimeFields.acme_certificate_status",
              "Certificate status",
            ),
            value: runtime.acme_certificate_status,
          },
          {
            label: t(
              "settings.serverSettings.runtimeFields.acme_certificate_expires_at",
              "Certificate expires",
            ),
            value: runtime.acme_certificate_expires_at,
          },
          {
            label: t(
              "settings.serverSettings.runtimeFields.acme_last_managed_at",
              "Certificate last managed",
            ),
            value: runtime.acme_last_managed_at,
          },
          {
            label: t(
              "settings.serverSettings.runtimeFields.current_browser_origin",
              "This browser's origin",
            ),
            value: browserCapabilities.data?.current_origin,
          },
          {
            label: t(
              "settings.serverSettings.runtimeFields.passkey_available",
              "Passkeys available here",
            ),
            value: yesNo(browserCapabilities.data?.passkey_available),
          },
          {
            label: t(
              "settings.serverSettings.runtimeFields.storage_location",
              "Default Storage Location",
            ),
            value: runtime.storage_location,
          },
          {
            label: t(
              "settings.serverSettings.runtimeFields.hardware_accel",
              "Hardware acceleration",
            ),
            value: runtime.hardware_accel,
          },
          {
            label: t(
              "settings.serverSettings.runtimeFields.repository_scan_interval_seconds",
              "Repository scan interval in seconds",
            ),
            value: runtime.repository_scan_interval_seconds,
          },
          {
            label: t("settings.serverSettings.runtimeFields.log_level", "Log level"),
            value: runtime.log_level,
          },
          {
            label: t(
              "settings.serverSettings.runtimeFields.lumen_discovery_enabled",
              "Lumen discovery",
            ),
            value: yesNo(runtime.lumen_discovery_enabled),
          },
        ]
      : [];

  const intervalLabel = t("settings.serverSettings.healthCheckInterval", "Health check interval");

  return (
    <LedgerPage header={<PageHeader title={t("settings.nav.server", "Server")} />}>
      {browserCapabilities.data?.insecure_transport ? (
        <Alert
          tone="warning"
          title={t(
            "auth.browserSecurity.insecureTitle",
            "This network connection is not encrypted.",
          )}
        >
          {t(
            "auth.browserSecurity.insecureBody",
            "Passwords, authenticator codes, session cookies, and media can be read on this network. Passkeys work on localhost or over HTTPS; remote HTTP devices must use password and TOTP.",
          )}
        </Alert>
      ) : null}

      <Section
        label={intervalLabel}
        description={t(
          "settings.serverSettings.healthCheckDescription",
          "Control how often the app pings the server for health status. Lower values update more frequently but may increase network usage.",
        )}
      >
        <Group>
          <Row
            name={intervalLabel}
            action={
              <>
                <Slider
                  aria-label={intervalLabel}
                  className="w-40"
                  min={1}
                  max={50}
                  step={0.5}
                  value={seconds}
                  onValueChange={setSeconds}
                />
                <span className="w-16 text-right font-mono text-mono whitespace-nowrap tabular-nums">
                  {seconds.toFixed(1)} s
                </span>
                <Button
                  variant="ghost"
                  size="sm"
                  disabled={seconds === DEFAULT_HEALTH_CHECK_SECONDS}
                  onClick={() => setSeconds(DEFAULT_HEALTH_CHECK_SECONDS)}
                >
                  {t("settings.serverSettings.reset", "Reset")}
                </Button>
              </>
            }
          />
        </Group>
      </Section>

      <GeocodingSection />

      <BackupSection />

      <Section
        label={t("settings.serverSettings.runtimeInfoTitle", "Runtime configuration")}
        description={t(
          "settings.serverSettings.runtimeInfoDescription",
          "Effective server configuration. Change these values in TOML and restart the server.",
        )}
      >
        {runtimeQuery.isLoading ? (
          <p className="text-body text-fg-muted">{t("common.loading", "Loading...")}</p>
        ) : runtimeQuery.isError || !runtime ? (
          <Alert
            tone="warning"
            action={
              <Button size="sm" onClick={() => void runtimeQuery.refetch()}>
                {t("common.retry", "Retry")}
              </Button>
            }
          >
            {t(
              "settings.serverSettings.runtimeInfoLoadError",
              "Runtime configuration is temporarily unavailable.",
            )}
          </Alert>
        ) : (
          <DefinitionList
            labelWidth={240}
            items={runtimeFields.map(({ label, value }) => ({
              label,
              value:
                value === undefined || value === "" ? null : (
                  <span className="font-mono text-mono break-all">{value}</span>
                ),
            }))}
          />
        )}
      </Section>
    </LedgerPage>
  );
}
