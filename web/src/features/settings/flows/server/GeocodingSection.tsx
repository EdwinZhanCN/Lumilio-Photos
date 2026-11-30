import { Alert, Button, Input, Select, Skeleton } from "@lumilio/ui";
import { Section } from "@/components/page";
import { Group, Row } from "@/components/ledger";
import { useI18n } from "@/lib/i18n.tsx";
import { SaveBar } from "../../components/SaveBar";
import { useGeocodingSettingsDraft, type GeocodingProvider } from "./useGeocodingSettingsDraft";

/** Reverse geocoding: which provider, if any, turns coordinates into place names. */
export default function GeocodingSection() {
  const { t } = useI18n();
  const {
    draft,
    setField,
    isDirty,
    isLoading,
    isSaving,
    save,
    reset,
    saveError,
    justSaved,
    canSave,
    query,
  } = useGeocodingSettingsDraft();

  const label = t("settings.serverSettings.geocoding.title", "Reverse geocoding");
  const description = t(
    "settings.serverSettings.geocoding.description",
    "Enabling a provider sends asset coordinates to the configured endpoint; Disabled keeps them local.",
  );

  if (query.isError) {
    return (
      <Section label={label} description={description}>
        <Alert
          tone="warning"
          action={
            <Button size="sm" onClick={() => void query.refetch()}>
              {t("common.retry", "Retry")}
            </Button>
          }
        >
          {t(
            "settings.serverSettings.geocoding.loadError",
            "Reverse-geocoding settings are temporarily unavailable.",
          )}
        </Alert>
      </Section>
    );
  }

  if (isLoading || !draft) {
    return (
      <Section label={label} description={description}>
        <div className="flex flex-col gap-2" aria-busy="true">
          <Skeleton className="h-11 w-full" />
          <Skeleton className="h-11 w-full" />
        </div>
      </Section>
    );
  }

  const providerOptions: Array<{ value: GeocodingProvider; label: string }> = [
    {
      value: "disabled",
      label: t("settings.serverSettings.geocoding.providers.disabled", "Disabled"),
    },
    {
      value: "nominatim",
      label: t("settings.serverSettings.geocoding.providers.nominatim", "Nominatim"),
    },
  ];
  const providerLabel = t("settings.serverSettings.geocoding.providerLabel", "Provider");
  const endpointLabel = t("settings.serverSettings.geocoding.endpointLabel", "Nominatim endpoint");
  const languageLabel = t("settings.serverSettings.geocoding.languageLabel", "Language");
  const userAgentLabel = t("settings.serverSettings.geocoding.userAgentLabel", "User-Agent");

  return (
    <Section label={label} description={description}>
      <Group>
        <Row
          icon="places"
          name={providerLabel}
          description={t(
            "settings.serverSettings.geocoding.providerDescription",
            "Disabled keeps coordinates local and performs no provider requests.",
          )}
          action={
            <Select
              aria-label={providerLabel}
              className="w-40"
              value={draft.provider}
              disabled={isSaving}
              onValueChange={(provider) => setField("provider", provider as GeocodingProvider)}
              options={providerOptions}
            />
          }
        />
        <Row
          name={endpointLabel}
          description={t(
            "settings.serverSettings.geocoding.endpointDescription",
            "Use an absolute HTTP(S) URL. Loopback and private-network endpoints are allowed.",
          )}
          action={
            <Input
              size="sm"
              type="url"
              className="w-full sm:w-64"
              aria-label={endpointLabel}
              value={draft.nominatim_endpoint}
              maxLength={2048}
              autoComplete="off"
              spellCheck={false}
              disabled={isSaving}
              onChange={(event) => setField("nominatim_endpoint", event.target.value)}
            />
          }
        />
        <Row
          name={languageLabel}
          description={t(
            "settings.serverSettings.geocoding.languageDescription",
            "Sent as the provider's language preference.",
          )}
          action={
            <Input
              size="sm"
              className="w-28"
              aria-label={languageLabel}
              list="geocoding-language-options"
              value={draft.language}
              maxLength={64}
              autoComplete="off"
              spellCheck={false}
              disabled={isSaving}
              onChange={(event) => setField("language", event.target.value)}
            />
          }
        />
        <Row
          name={userAgentLabel}
          description={t(
            "settings.serverSettings.geocoding.userAgentDescription",
            "Requests identify themselves with this value. Do not include credentials or personal data.",
          )}
          action={
            <Input
              size="sm"
              className="w-full sm:w-64"
              aria-label={userAgentLabel}
              value={draft.user_agent}
              maxLength={512}
              autoComplete="off"
              spellCheck={false}
              disabled={isSaving}
              onChange={(event) => setField("user_agent", event.target.value)}
            />
          }
        />
      </Group>
      <datalist id="geocoding-language-options">
        <option value="en" />
        <option value="zh" />
      </datalist>
      <SaveBar
        dirty={isDirty}
        saving={isSaving}
        saved={justSaved}
        error={saveError}
        canSave={canSave}
        onSave={save}
        onReset={reset}
      />
    </Section>
  );
}
