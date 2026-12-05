import { useEffect, useState, type FormEvent } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { Alert, Dialog, Field, Input } from "@lumilio/ui";
import { useMessage } from "@/features/notifications";
import { $api } from "@/lib/http-commons/queryClient";
import { useI18n } from "@/lib/i18n";
import { localizeAPIProblem } from "@/lib/http-commons/problem";
import type { RepositoryRef } from "../../types";
import { validateRepositoryName, type RepositoryNameError } from "../../model/repositorySetup";

const FORM_ID = "rename-repository-form";

/**
 * Renaming is one short value, but it is reached from a menu rather than where
 * the name is shown, and it carries Server validation and a failure state, so
 * it stays a dialog rather than an inline edit.
 */
export default function RenameRepositoryModal({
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
  const queryClient = useQueryClient();
  const renameMutation = $api.useMutation("post", "/api/v1/storage/repositories/{id}/rename");
  const [name, setName] = useState(repository.rawName);
  const [failure, setFailure] = useState<string | null>(null);
  const nameError = validateRepositoryName(name);

  useEffect(() => {
    if (isOpen) {
      setName(repository.rawName);
      setFailure(null);
    }
  }, [isOpen, repository.rawName]);

  const unchanged = name === repository.rawName;

  const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (nameError || renameMutation.isPending || unchanged) return;
    setFailure(null);
    try {
      await renameMutation.mutateAsync({
        params: { path: { id: repository.id } },
        body: { name },
      });
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ["get", "/api/v1/storage/view"] }),
        queryClient.invalidateQueries({ queryKey: ["get", "/api/v1/storage/targets"] }),
      ]);
      showMessage(
        "success",
        t("manage.repositories.renameSuccess", 'Renamed Repository to "{{name}}".', { name }),
      );
      onClose();
    } catch (error) {
      setFailure(
        localizeAPIProblem(
          error,
          t,
          t("manage.repositories.renameFailed", "Repository could not be renamed."),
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
      size="sm"
      title={t("manage.repositories.renameTitle", "Rename Repository")}
      description={repository.rawName}
      primaryAction={{
        label: t("manage.repositories.renameSubmit", "Save name"),
        form: FORM_ID,
        pending: renameMutation.isPending,
        disabled: nameError !== null || unchanged,
      }}
      error={failure ? <Alert tone="danger">{failure}</Alert> : undefined}
    >
      <form id={FORM_ID} onSubmit={handleSubmit}>
        <Field
          label={t("manage.repositories.renameLabel", "Display name")}
          hint={t(
            "manage.repositories.createNameHint",
            "This display name can be changed later without moving files.",
          )}
          error={name.length > 0 && nameError ? renameNameErrorMessage(nameError, t) : undefined}
          required
        >
          <Input
            value={name}
            onChange={(event) => setName(event.target.value)}
            disabled={renameMutation.isPending}
            autoFocus
          />
        </Field>
      </form>
    </Dialog>
  );
}

function renameNameErrorMessage(
  error: RepositoryNameError | null,
  t: ReturnType<typeof useI18n>["t"],
): string {
  switch (error) {
    case "required":
      return t("manage.repositories.createNameRequired", "Enter a Repository name.");
    case "leadingOrTrailingSpace":
      return t(
        "manage.repositories.createNameEdgeSpace",
        "The name cannot start or end with a space.",
      );
    case "tooManyCharacters":
      return t(
        "manage.repositories.createNameTooManyCharacters",
        "The name cannot exceed 80 characters.",
      );
    case "tooManyBytes":
      return t(
        "manage.repositories.createNameTooManyBytes",
        "The name cannot exceed 240 UTF-8 bytes.",
      );
    case "controlCharacter":
      return t(
        "manage.repositories.createNameControlCharacter",
        "The name cannot contain control characters.",
      );
    default:
      return "";
  }
}
