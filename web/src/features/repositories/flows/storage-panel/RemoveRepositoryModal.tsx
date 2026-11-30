import { useEffect, useState, type FormEvent } from "react";
import { DefinitionList } from "@/components/ledger";
import { Alert, Dialog, Field, Input, Skeleton } from "@lumilio/ui";
import { useMessage } from "@/features/notifications";
import { $api } from "@/lib/http-commons/queryClient";
import { useI18n } from "@/lib/i18n";
import { localizeAPIProblem } from "@/lib/http-commons/problem";
import type { components } from "@/lib/http-commons/schema";
import { formatBytes } from "@/lib/utils/formatters";
import { useRemoveRepository } from "../../api/useRemoveRepository";
import type { RepositoryRef } from "../../types";

const FORM_ID = "remove-repository-form";

/**
 * Removing a Repository from Lumilio keeps its files but cannot be undone in
 * the catalog, so the dialog names the Repository, states what is kept and
 * what is lost, shows the measured impact, and asks for the name to be typed.
 */
export default function RemoveRepositoryModal({
  repository,
  isOpen,
  onClose,
}: {
  repository: RepositoryRef;
  isOpen: boolean;
  onClose: () => void;
}) {
  const { t } = useI18n();
  const showMessage = useMessage();
  const [confirmationName, setConfirmationName] = useState("");
  const [failure, setFailure] = useState<string | null>(null);
  const removal = useRemoveRepository();
  const impactMutation = $api.useMutation(
    "post",
    "/api/v1/storage/repositories/{id}/detach-impact",
  );
  const [impact, setImpact] = useState<
    components["schemas"]["dto.RepositoryRemovalImpactDTO"] | undefined
  >(undefined);
  const [impactLoading, setImpactLoading] = useState(false);
  const [impactError, setImpactError] = useState(false);

  useEffect(() => {
    if (!isOpen) {
      setConfirmationName("");
      setImpact(undefined);
      setImpactError(false);
      setFailure(null);
      return;
    }
    if (!repository.id) return;

    let cancelled = false;
    setImpactLoading(true);
    setImpactError(false);
    void impactMutation
      .mutateAsync({ params: { path: { id: repository.id } } })
      .then((data) => {
        if (!cancelled) setImpact(data);
      })
      .catch(() => {
        if (!cancelled) setImpactError(true);
      })
      .finally(() => {
        if (!cancelled) setImpactLoading(false);
      });

    return () => {
      cancelled = true;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps -- mutateAsync identity is unstable
  }, [isOpen, repository.id]);

  const confirmed = confirmationName === repository.rawName;
  const count = (value: number | undefined) => (value ?? 0).toLocaleString();

  const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!confirmed || removal.isPending || impactLoading || impactError) return;
    setFailure(null);
    try {
      await removal.removeRepository(repository.id, confirmationName);
      showMessage(
        "success",
        t(
          "manage.repositories.removeSuccess",
          'Removed "{{name}}" from Lumilio. Files on disk were preserved.',
          { name: repository.rawName },
        ),
      );
      setConfirmationName("");
      onClose();
    } catch (error) {
      setFailure(
        localizeAPIProblem(
          error,
          t,
          t("manage.repositories.removeFailed", "Could not remove this Repository."),
        ),
      );
    }
  };

  return (
    <Dialog
      open={isOpen}
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      role="alertdialog"
      title={t("manage.repositories.removeTitle", "Remove {{name}} from Lumilio?", {
        name: repository.rawName,
      })}
      description={t(
        "manage.repositories.removeSafetyWarning",
        "Files on disk will be preserved, with their ratings, likes and tags, which come back if you reopen this Repository. Albums, People, Events and share links live only in the Lumilio catalog and do not come back.",
      )}
      primaryAction={{
        label: t("manage.repositories.removeAction", "Remove {{name}}", {
          name: repository.rawName,
        }),
        variant: "danger",
        form: FORM_ID,
        pending: removal.isPending,
        disabled: !confirmed || impactLoading || impactError,
      }}
      error={failure ? <Alert tone="danger">{failure}</Alert> : undefined}
    >
      <div className="flex flex-col gap-4">
        {impactLoading ? (
          <div className="flex flex-col gap-2" aria-busy="true">
            <Skeleton className="h-4 w-48" />
            <Skeleton className="h-4 w-40" />
            <Skeleton className="h-4 w-44" />
          </div>
        ) : impactError ? (
          <Alert tone="danger">
            {t("manage.repositories.removeImpactFailed", "Could not load removal impact.")}
          </Alert>
        ) : (
          <DefinitionList
            labelWidth={176}
            items={[
              {
                label: t("manage.repositories.removeAssetCount", "Catalog assets"),
                value: count(impact?.asset_count),
              },
              {
                label: t("manage.repositories.removeAlbumCount", "Affected albums"),
                value: count(impact?.album_count),
              },
              {
                label: t("manage.repositories.removeTaskCount", "Queued or active tasks"),
                value: count(impact?.active_task_count),
              },
              {
                label: t("manage.repositories.removeCloudImportCount", "Cloud import receipts"),
                value: count(impact?.cloud_import_count),
              },
              {
                label: t("manage.repositories.removeCatalogBytes", "Cataloged media size"),
                value: formatBytes(impact?.catalog_media_bytes ?? 0),
              },
            ]}
          />
        )}
        <form id={FORM_ID} onSubmit={handleSubmit}>
          <Field
            label={t("manage.repositories.removeConfirmationLabel", 'Type "{{name}}" to confirm', {
              name: repository.rawName,
            })}
          >
            <Input
              value={confirmationName}
              onChange={(event) => setConfirmationName(event.target.value)}
              autoComplete="off"
              disabled={removal.isPending}
            />
          </Field>
        </form>
      </div>
    </Dialog>
  );
}
