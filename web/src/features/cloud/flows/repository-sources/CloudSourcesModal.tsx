import { useMemo, useState, type FormEvent, type ReactNode } from "react";
import { CloudDownload, Pause, Play, TriangleAlert } from "lucide-react";
import { Alert, Badge, Button, Dialog, Field, Input, Select, Skeleton } from "@lumilio/ui";
import { Group, Row } from "@/components/ledger";
import { useMessage } from "@/features/notifications";
import { useI18n } from "@/lib/i18n";
import { localizeAPIProblem } from "@/lib/http-commons/problem";
import { useCloudCredentials } from "../../api/useCloudCredentials";
import {
  useBindRepositoryCloudSource,
  useCancelCloudImport,
  useRepositoryCloudStatus,
  useResumeCloudImport,
  useStartRepositoryCloudImport,
} from "../../api/useRepositoryCloud";

const FORM_ID = "cloud-sources-bind-form";

/**
 * The cloud sources of one Repository: each connected account as a row with
 * its import state and one action, and a form to connect another. Failures
 * show inside the dialog, which cannot be dismissed while an action runs.
 */
export default function CloudSourcesModal({
  repositoryId,
  repositoryName,
  isOpen,
  onClose,
}: {
  repositoryId: string;
  repositoryName: string;
  isOpen: boolean;
  onClose: () => void;
}) {
  const { t } = useI18n();
  const showMessage = useMessage();
  const statusQuery = useRepositoryCloudStatus(repositoryId, isOpen);
  const credentialsQuery = useCloudCredentials();
  const bindMutation = useBindRepositoryCloudSource();
  const startMutation = useStartRepositoryCloudImport();
  const cancelMutation = useCancelCloudImport();
  const resumeMutation = useResumeCloudImport();
  const [credentialId, setCredentialId] = useState("");
  const [remoteAlbum, setRemoteAlbum] = useState("");
  const [failure, setFailure] = useState<string | null>(null);
  const connectedCredentials = useMemo(
    () => (credentialsQuery.data?.credentials ?? []).filter((item) => item.status === "connected"),
    [credentialsQuery.data?.credentials],
  );
  const sources = statusQuery.data?.sources ?? [];
  const busy =
    bindMutation.isPending ||
    startMutation.isPending ||
    cancelMutation.isPending ||
    resumeMutation.isPending;

  const runAction = async (action: () => Promise<unknown>, fallback: string) => {
    setFailure(null);
    try {
      await action();
    } catch (error) {
      setFailure(localizeAPIProblem(error, t, fallback));
    }
  };

  const bind = async (event: FormEvent) => {
    event.preventDefault();
    if (!credentialId || busy) return;
    setFailure(null);
    try {
      await bindMutation.mutateAsync({
        params: { path: { id: repositoryId } },
        body: {
          credential_id: credentialId,
          remote_scope: remoteAlbum.trim() ? { album: remoteAlbum.trim() } : {},
        },
      });
      setCredentialId("");
      setRemoteAlbum("");
      showMessage(
        "success",
        t("cloud.sources.bound", "Cloud source connected and its first import started."),
      );
    } catch (error) {
      setFailure(
        localizeAPIProblem(
          error,
          t,
          t("cloud.sources.bindFailed", "Unable to connect cloud source."),
        ),
      );
    }
  };

  const runState = (status: string | undefined): ReactNode => {
    switch (status) {
      case "queued":
        return <Badge>{t("cloud.sources.status.queued", "Queued")}</Badge>;
      case "running":
        return <Badge>{t("cloud.sources.status.running", "Importing")}</Badge>;
      case "cancelling":
        return <Badge>{t("cloud.sources.status.cancelling", "Cancelling")}</Badge>;
      case "cancelled":
        return (
          <Badge tone="warning" icon={<TriangleAlert />}>
            {t("cloud.sources.status.cancelled", "Cancelled")}
          </Badge>
        );
      case "interrupted":
        return (
          <Badge tone="warning" icon={<TriangleAlert />}>
            {t("cloud.sources.status.interrupted", "Interrupted")}
          </Badge>
        );
      case "failed":
        return (
          <Badge tone="danger" icon={<TriangleAlert />}>
            {t("cloud.sources.status.failed", "Failed")}
          </Badge>
        );
      default:
        return undefined;
    }
  };

  const count = (value: number | undefined) => (value ? value.toLocaleString() : null);

  return (
    <Dialog
      open={isOpen}
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      size="lg"
      title={t("cloud.sources.title", "Cloud sources")}
      description={repositoryName}
      cancelLabel={t("common.close", "Close")}
      primaryAction={{
        label: t("cloud.sources.connectAndImport", "Connect and import"),
        form: FORM_ID,
        pending: bindMutation.isPending,
        disabled: !credentialId || busy,
      }}
      error={failure ? <Alert tone="danger">{failure}</Alert> : undefined}
      dismissible={!busy}
    >
      <div className="flex flex-col gap-6">
        {statusQuery.isLoading ? (
          <div className="flex flex-col gap-2" aria-busy="true">
            <Skeleton className="h-11 w-full" />
          </div>
        ) : statusQuery.isError ? (
          <Alert
            tone="warning"
            action={
              <Button size="sm" onClick={() => void statusQuery.refetch()}>
                {t("common.retry", "Retry")}
              </Button>
            }
          >
            {t("cloud.sources.loadError", "Cloud sources could not be loaded.")}
          </Alert>
        ) : sources.length === 0 ? (
          <p className="text-body text-fg-muted">
            {t("cloud.sources.empty", "No cloud source is connected to this Repository.")}
          </p>
        ) : (
          <Group
            aria-label={t("cloud.sources.title", "Cloud sources")}
            nameLabel={t("cloud.sources.columns.account", "Account")}
            columns={[
              { label: t("cloud.sources.columns.album", "Remote album"), width: 120 },
              { label: t("cloud.sources.columns.imported", "Imported"), align: "right", width: 80 },
              { label: t("cloud.sources.columns.failed", "Failed"), align: "right", width: 64 },
            ]}
          >
            {sources.map((source) => {
              const credential = source.credential;
              if (!credential?.id) return null;
              const credentialIdOfRow = credential.id;
              const run = source.latest_run;
              const runId = run?.id;
              const running =
                run?.status === "queued" ||
                run?.status === "running" ||
                run?.status === "cancelling";
              const resumable =
                run?.status !== undefined &&
                ["cancelled", "failed", "interrupted"].includes(run.status);
              let action: ReactNode;
              if (running && runId) {
                action = (
                  <Button
                    size="sm"
                    leadingIcon={<Pause />}
                    pending={cancelMutation.isPending}
                    disabled={busy}
                    onClick={() =>
                      void runAction(
                        () => cancelMutation.mutateAsync({ params: { path: { id: runId } } }),
                        t("cloud.sources.cancelFailed", "Unable to cancel the import."),
                      )
                    }
                  >
                    {t("cloud.sources.cancel", "Cancel")}
                  </Button>
                );
              } else if (resumable && runId) {
                action = (
                  <Button
                    size="sm"
                    leadingIcon={<Play />}
                    pending={resumeMutation.isPending}
                    disabled={busy}
                    onClick={() =>
                      void runAction(
                        () => resumeMutation.mutateAsync({ params: { path: { id: runId } } }),
                        t("cloud.sources.resumeFailed", "Unable to resume the import."),
                      )
                    }
                  >
                    {t("cloud.sources.resume", "Resume")}
                  </Button>
                );
              } else {
                action = (
                  <Button
                    size="sm"
                    leadingIcon={<CloudDownload />}
                    pending={startMutation.isPending}
                    disabled={busy}
                    onClick={() =>
                      void runAction(
                        () =>
                          startMutation.mutateAsync({
                            params: { path: { id: repositoryId } },
                            body: { credential_id: credentialIdOfRow },
                          }),
                        t("cloud.sources.importFailed", "Unable to start the import."),
                      )
                    }
                  >
                    {t("cloud.sources.importNow", "Import now")}
                  </Button>
                );
              }
              return (
                <Row
                  key={credentialIdOfRow}
                  icon="cloud-import"
                  name={credential.display_name}
                  description={credential.provider_title}
                  mono={credential.masked_identity}
                  cells={[
                    source.remote_scope?.album ?? null,
                    count(run?.imported_count),
                    count(run?.failed_count),
                  ]}
                  state={runState(run?.status)}
                  action={action}
                />
              );
            })}
          </Group>
        )}

        <form id={FORM_ID} className="flex flex-col gap-4" onSubmit={(event) => void bind(event)}>
          <h3 className="text-title">{t("cloud.sources.add", "Connect another source")}</h3>
          <Field label={t("cloud.sources.credential", "Cloud account")} required>
            <Select
              value={credentialId}
              onValueChange={setCredentialId}
              placeholder={t("cloud.sources.selectCredential", "Select a connected account")}
              options={connectedCredentials.map((credential) => ({
                value: credential.id ?? "",
                label: `${credential.display_name} ${credential.masked_identity}`,
              }))}
              disabled={busy}
            />
          </Field>
          <Field
            label={t("cloud.sources.album", "Remote album (optional)")}
            hint={t(
              "cloud.sources.albumHint",
              "Leave empty for All Photos. The selected album remains fixed for resumed imports.",
            )}
          >
            <Input
              value={remoteAlbum}
              onChange={(event) => setRemoteAlbum(event.target.value)}
              placeholder={t("cloud.sources.albumPlaceholder", "Favorites")}
              disabled={busy}
            />
          </Field>
        </form>
      </div>
    </Dialog>
  );
}
