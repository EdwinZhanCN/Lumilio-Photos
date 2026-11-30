import { useCallback, useEffect, useState, type FormEvent, type ReactNode } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { Alert, Button, Dialog, Field, Input, Switch, Textarea } from "@lumilio/ui";
import { useI18n } from "@/lib/i18n.tsx";
import { $api } from "@/lib/http-commons/queryClient";
import { localizeProblem } from "@/lib/http-commons/problem";
import { assetUrls } from "@/lib/assets/assetUrls";
import PhotoPicker from "@/features/assets/picker";
import type { Album } from "@/lib/albums/types";
import { ALBUMS_QUERY_KEY } from "../../../api/useAlbums";

interface AlbumFormModalProps {
  open: boolean;
  mode: "create" | "edit";
  /** The album being edited; required when `mode === "edit"`. */
  album?: Album | null;
  onClose: () => void;
  /** Called after a successful create/edit, after caches are invalidated. */
  onSaved?: () => void;
}

/**
 * Create or edit an album in one dialog, so the two jobs stay identical. Drives
 * `POST /albums` in create mode and `PUT /albums/{id}` in edit mode. The cover is
 * chosen by swapping the dialog body for {@link PhotoPicker}; Back returns to the form.
 * A failure is shown inside the dialog, which cannot be dismissed while saving.
 */
export function AlbumFormModal({
  open,
  mode,
  album,
  onClose,
  onSaved,
}: AlbumFormModalProps): ReactNode {
  const { t } = useI18n();
  const queryClient = useQueryClient();

  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [coverId, setCoverId] = useState<string | null>(null);
  const [isFieldGuide, setIsFieldGuide] = useState(false);
  const [isChoosingCover, setIsChoosingCover] = useState(false);
  const [failure, setFailure] = useState<unknown>(null);

  const createMutation = $api.useMutation("post", "/api/v1/albums");
  const updateMutation = $api.useMutation("put", "/api/v1/albums/{id}");
  const isSubmitting = createMutation.isPending || updateMutation.isPending;
  const isEdit = mode === "edit";

  // Seed the form whenever the dialog opens (or targets a different album).
  const seedKey = open ? `${mode}:${album?.album_id ?? "new"}` : "closed";
  useEffect(() => {
    if (!open) return;
    if (mode === "edit" && album) {
      setName(album.album_name ?? "");
      setDescription(album.description ?? "");
      setCoverId(album.cover_asset_id ?? album.display_cover_asset_id ?? null);
      setIsFieldGuide(album.album_type === "bio");
    } else {
      setName("");
      setDescription("");
      setCoverId(null);
      setIsFieldGuide(false);
    }
    setIsChoosingCover(false);
    setFailure(null);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [seedKey]);

  const handlePhotoSelect = useCallback((id: string) => {
    setCoverId(id);
    setIsChoosingCover(false);
  }, []);

  const canSubmit =
    name.trim().length > 0 && (mode === "edit" || Boolean(coverId)) && !isSubmitting;

  const handleSubmit = async (event: FormEvent) => {
    event.preventDefault();
    if (!canSubmit) return;
    setFailure(null);
    try {
      if (mode === "edit" && album?.album_id != null) {
        await updateMutation.mutateAsync({
          params: { path: { id: album.album_id } },
          body: {
            album_name: name.trim(),
            description,
            album_type: isFieldGuide ? "bio" : "default",
            ...(coverId ? { cover_asset_id: coverId } : {}),
          },
        });
      } else {
        await createMutation.mutateAsync({
          body: {
            album_name: name.trim(),
            description,
            cover_asset_id: coverId ?? undefined,
            album_type: isFieldGuide ? "bio" : undefined,
          },
        });
      }
      await queryClient.invalidateQueries({ queryKey: ALBUMS_QUERY_KEY });
      if (mode === "edit" && album?.album_id != null) {
        await queryClient.invalidateQueries({ queryKey: ["get", "/api/v1/albums/{id}"] });
      }
      onSaved?.();
      onClose();
    } catch (error) {
      console.error("Failed to save album:", error);
      setFailure(error);
    }
  };

  const failureText = failure
    ? localizeProblem(
        failure,
        t,
        isEdit
          ? t("collections.albumForm.saveError", "The album could not be saved.")
          : t("collections.messages.createError", "The album could not be created."),
      )
    : null;

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (next) return;
        if (isChoosingCover) setIsChoosingCover(false);
        else onClose();
      }}
      size={isChoosingCover ? "lg" : "md"}
      title={
        isChoosingCover
          ? t("collections.createModal.coverPicker.title", "Choose a cover")
          : isEdit
            ? t("collections.albumForm.editTitle", "Edit album")
            : t("collections.newAlbum", "New album")
      }
      cancelLabel={isChoosingCover ? t("common.back", "Back") : undefined}
      primaryAction={
        isChoosingCover
          ? undefined
          : {
              label: isEdit
                ? t("collections.albumForm.save", "Save changes")
                : t("collections.createModal.actions.create", "Create album"),
              form: "album-form",
              pending: isSubmitting,
              disabled: !canSubmit,
            }
      }
      error={
        failureText && !isChoosingCover ? <Alert tone="danger">{failureText}</Alert> : undefined
      }
    >
      {isChoosingCover ? (
        <div className="-mx-5 -my-4 h-112">
          <PhotoPicker scopeId="photo-picker:album-cover" onSelect={handlePhotoSelect} />
        </div>
      ) : (
        <form id="album-form" onSubmit={handleSubmit} className="flex flex-col gap-4">
          <Field label={t("collections.createModal.fields.name.label", "Album name")} required>
            <Input
              value={name}
              placeholder={t(
                "collections.createModal.fields.name.placeholder",
                "For example, Summer 2024",
              )}
              onChange={(event) => setName(event.target.value)}
            />
          </Field>
          <Field label={t("collections.createModal.fields.description.label", "Description")}>
            <Textarea
              rows={3}
              value={description}
              placeholder={t(
                "collections.createModal.fields.description.placeholder",
                "What this album holds.",
              )}
              onChange={(event) => setDescription(event.target.value)}
            />
          </Field>
          <Field
            label={t("collections.createModal.fields.cover.label", "Cover")}
            hint={
              mode === "create" && !coverId
                ? t(
                    "collections.createModal.fields.cover.requiredHint",
                    "A new album needs a cover.",
                  )
                : undefined
            }
          >
            <div className="flex items-center gap-3">
              <div className="size-20 shrink-0 overflow-hidden rounded-sm bg-bg-sunken">
                {coverId ? (
                  <img
                    src={assetUrls.getThumbnailUrl(coverId, "medium")}
                    alt=""
                    className="size-full object-cover"
                  />
                ) : null}
              </div>
              <Button onClick={() => setIsChoosingCover(true)}>
                {coverId
                  ? t("collections.createModal.fields.cover.change", "Change cover")
                  : t("collections.createModal.fields.cover.choose", "Choose a cover")}
              </Button>
            </div>
          </Field>
          <Switch
            checked={isFieldGuide}
            onCheckedChange={setIsFieldGuide}
            label={t("collections.createModal.fields.bioAlbum.label", "Field guide")}
            description={t(
              "collections.createModal.fields.bioAlbum.hint",
              "Identify species in assets added to this album with BioCLIP Species Recognition.",
            )}
          />
        </form>
      )}
    </Dialog>
  );
}

export default AlbumFormModal;
