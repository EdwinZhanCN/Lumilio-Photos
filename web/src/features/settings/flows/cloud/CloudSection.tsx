import { Check, Plus, TriangleAlert } from "lucide-react";
import { useMemo, useState } from "react";
import { Alert, Badge, Button, ConfirmDialog, MenuItem, Skeleton } from "@lumilio/ui";
import { LedgerPage, PageHeader, Section } from "@/components/page";
import { Group, Row } from "@/components/ledger";
import { localizeProblem } from "@/lib/http-commons/problem";
import { useI18n } from "@/lib/i18n.tsx";
import { useMessage } from "@/features/notifications";
import {
  createProviderTextResolver,
  useCloudCredentials,
  useCloudProviders,
  useDisconnectCloudCredential,
  useReconnectCloudCredential,
  useRemoveCloudCredential,
  type CloudCredential,
} from "@/features/cloud";
import { AddCredentialDialog, type ResumeChallenge } from "./AddCredentialDialog";
import { credentialStatusLabel } from "./cloudCopy";

type Confirming = { credential: CloudCredential; action: "disconnect" | "remove" } | null;

/** Settings, Cloud import: connected sources as rows, each with its state and one action. */
export default function CloudSection() {
  const { t } = useI18n();
  const showMessage = useMessage();
  const providerText = createProviderTextResolver(t);
  const providersQuery = useCloudProviders();
  const credentialsQuery = useCloudCredentials();
  const disconnectCredential = useDisconnectCloudCredential();
  const reconnectCredential = useReconnectCloudCredential();
  const removeCredential = useRemoveCloudCredential();

  const [addOpen, setAddOpen] = useState(false);
  const [resume, setResume] = useState<ResumeChallenge | null>(null);
  const [confirming, setConfirming] = useState<Confirming>(null);
  const [error, setError] = useState<string | null>(null);

  const providers = useMemo(() => providersQuery.data?.providers ?? [], [providersQuery.data]);
  const credentials = useMemo(
    () => credentialsQuery.data?.credentials ?? [],
    [credentialsQuery.data],
  );

  const openAdd = (next: ResumeChallenge | null) => {
    setError(null);
    setResume(next);
    setAddOpen(true);
  };

  const handleReconnect = async (credential: CloudCredential) => {
    setError(null);
    try {
      const result = await reconnectCredential.mutateAsync({
        params: { path: { id: credential.id ?? "" } },
        body: { inputs: {} },
      });
      if (result.auth_status === "connected") {
        showMessage(
          "success",
          t("settings.cloud.messages.reconnected", "Cloud credential reconnected."),
        );
      } else if (result.auth_status === "password_required") {
        setError(
          t(
            "settings.cloud.errors.sessionExpired",
            "Session expired. Please re-add this credential with your password.",
          ),
        );
      } else if (
        result.auth_status === "challenge_required" &&
        result.challenge &&
        result.credential
      ) {
        openAdd({ credential: result.credential, challenge: result.challenge });
      }
    } catch (cause) {
      setError(
        localizeProblem(
          cause,
          t,
          t("settings.cloud.errors.reconnectFailed", "Failed to reconnect credential."),
        ),
      );
    }
  };

  const handleConfirmed = async () => {
    if (!confirming) return;
    const { credential, action } = confirming;
    setError(null);
    try {
      if (action === "disconnect") {
        await disconnectCredential.mutateAsync({ params: { path: { id: credential.id ?? "" } } });
        showMessage(
          "success",
          t("settings.cloud.messages.disconnected", "Cloud credential disconnected."),
        );
      } else {
        await removeCredential.mutateAsync({ params: { path: { id: credential.id ?? "" } } });
        showMessage("success", t("settings.cloud.messages.removed", "Cloud credential removed."));
      }
      setConfirming(null);
    } catch (cause) {
      setError(
        action === "disconnect"
          ? localizeProblem(
              cause,
              t,
              t("settings.cloud.errors.disconnectFailed", "Failed to disconnect credential."),
            )
          : localizeProblem(
              cause,
              t,
              t("settings.cloud.errors.removeFailed", "Failed to remove credential."),
            ),
      );
    }
  };

  const stateFor = (credential: CloudCredential) => {
    const label = credentialStatusLabel(credential.status, t);
    switch (credential.status) {
      case "connected":
        return (
          <Badge variant="plain" icon={<Check />}>
            {label}
          </Badge>
        );
      case "pending_challenge":
        return (
          <Badge variant="plain" tone="warning" icon={<TriangleAlert />}>
            {label}
          </Badge>
        );
      case "error":
        return (
          <Badge variant="plain" tone="danger" icon={<TriangleAlert />}>
            {label}
          </Badge>
        );
      default:
        return <span className="text-caption text-fg-muted">{label}</span>;
    }
  };

  const actionFor = (credential: CloudCredential) => {
    if (credential.status === "disabled" || credential.status === "error") {
      return (
        <Button
          size="sm"
          pending={reconnectCredential.isPending}
          disabled={!credential.id}
          onClick={() => void handleReconnect(credential)}
        >
          {t("settings.cloud.reconnect", "Reconnect")}
        </Button>
      );
    }
    if (credential.status === "connected") {
      return (
        <Button
          size="sm"
          disabled={!credential.id}
          onClick={() => setConfirming({ credential, action: "disconnect" })}
        >
          {t("settings.cloud.disconnect", "Disconnect")}
        </Button>
      );
    }
    return undefined;
  };

  const confirmingName = confirming?.credential.display_name ?? "";
  const mutationPending = disconnectCredential.isPending || removeCredential.isPending;

  return (
    <LedgerPage
      header={
        <PageHeader
          title={t("settings.nav.cloudImport", "Cloud import")}
          actions={
            <Button
              variant="ink"
              leadingIcon={<Plus />}
              disabled={providers.length === 0}
              onClick={() => openAdd(null)}
            >
              {t("settings.cloud.addCredential", "Add credential")}
            </Button>
          }
        />
      }
    >
      <Section
        label={t("settings.cloud.savedTitle", "Saved credentials")}
        description={t(
          "settings.cloud.pageDescription",
          "Manage connected cloud providers and credentials.",
        )}
      >
        {error && !confirming ? <Alert tone="danger">{error}</Alert> : null}
        {credentialsQuery.isLoading ? (
          <div className="flex flex-col gap-2" aria-busy="true">
            <Skeleton className="h-11 w-full" />
            <Skeleton className="h-11 w-full" />
          </div>
        ) : credentialsQuery.isError ? (
          <Alert
            tone="warning"
            action={
              <Button size="sm" onClick={() => void credentialsQuery.refetch()}>
                {t("common.retry", "Retry")}
              </Button>
            }
          >
            {t("settings.cloud.loadError", "Saved credentials could not be loaded.")}
          </Alert>
        ) : credentials.length === 0 ? (
          <p className="text-body text-fg-muted">
            {t("settings.cloud.empty", "No cloud credentials are configured.")}
          </p>
        ) : (
          <Group aria-label={t("settings.cloud.savedTitle", "Saved credentials")}>
            {credentials.map((credential) => (
              <Row
                key={credential.id}
                icon="cloud-import"
                name={credential.display_name}
                description={providerText(credential.provider_title) || credential.provider}
                mono={credential.masked_identity}
                state={stateFor(credential)}
                action={actionFor(credential)}
                menu={
                  <MenuItem
                    danger
                    disabled={!credential.id}
                    onSelect={() => setConfirming({ credential, action: "remove" })}
                  >
                    {t("settings.cloud.remove", "Remove")}
                  </MenuItem>
                }
              />
            ))}
          </Group>
        )}
      </Section>

      <AddCredentialDialog
        open={addOpen}
        onOpenChange={setAddOpen}
        resume={resume}
        onDone={(message) => showMessage("success", message)}
      />

      <ConfirmDialog
        open={confirming !== null}
        onOpenChange={(next) => {
          if (!next) setConfirming(null);
        }}
        tone={confirming?.action === "remove" ? "danger" : "default"}
        title={
          confirming?.action === "remove"
            ? t("settings.cloud.removeTitle", {
                defaultValue: "Remove {{name}}?",
                name: confirmingName,
              })
            : t("settings.cloud.disconnectTitle", {
                defaultValue: "Disconnect {{name}}?",
                name: confirmingName,
              })
        }
        description={
          confirming?.action === "remove"
            ? t(
                "settings.cloud.removeBody",
                "This permanently deletes the credential and its session data. Imported Assets stay in their Repository.",
              )
            : t(
                "settings.cloud.disconnectBody",
                "Active imports will stop. You can reconnect later.",
              )
        }
        confirmLabel={
          confirming?.action === "remove"
            ? t("settings.cloud.removeConfirm", {
                defaultValue: "Remove {{name}}",
                name: confirmingName,
              })
            : t("settings.cloud.disconnectConfirm", {
                defaultValue: "Disconnect {{name}}",
                name: confirmingName,
              })
        }
        pending={mutationPending}
        onConfirm={() => void handleConfirmed()}
        error={error && confirming ? <Alert tone="danger">{error}</Alert> : undefined}
      />
    </LedgerPage>
  );
}
