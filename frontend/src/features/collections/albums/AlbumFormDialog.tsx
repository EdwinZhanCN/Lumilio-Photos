// web/'s AlbumFormModal: create or edit an album in one dialog. A new album
// needs a name and a cover; the cover is chosen by swapping the form for a
// photo picker (the Assets wall, a press picks), and Back returns to it. A
// failure shows inside the dialog, which cannot be dismissed while saving.
import { Image, signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Button, Field, TextArea } from "lumilio-ui";
import { Switch } from "lumilio-ui/controls";
import { Dialog } from "lumilio-ui/overlays";
import { assetUrls } from "../../../lib/assets";
import { localizeAPIProblem } from "../../../lib/problem";
import { AssetsWall, getBrowseItemAsset } from "../../assets";
import { createAlbum, updateAlbum, type Album } from "./api";

/**
 * The visible label over a control that is not a text field (web/'s Field
 * label): drawn as lumilio-ui's Field draws its own, and hidden from
 * assistive technology because the control carries the same name.
 */
function FormLabel(props: { children: string }) {
  return (
    <Text accessibilityElementsHidden class="text-xs font-medium text-fg-muted">
      {props.children}
    </Text>
  );
}

export function AlbumFormDialog(props: { album?: Album; onClose: () => void; onSaved: (album?: Album) => void }) {
  const editing = props.album !== undefined;
  const name = signal(props.album?.album_name ?? "");
  const description = signal(props.album?.description ?? "");
  const coverId = signal<string | null>(props.album?.cover_asset_id ?? props.album?.display_cover_asset_id ?? null);
  const fieldGuide = signal(props.album?.album_type === "bio");
  const choosingCover = signal(false);
  const failure = signal("");
  const busy = signal(false);
  const canSubmit = () => name().trim().length > 0 && (editing || coverId() !== null) && !busy();

  async function submit() {
    if (!canSubmit()) return;
    busy.set(true);
    failure.set("");
    try {
      if (editing) {
        await updateAlbum(props.album!.album_id, {
          album_name: name().trim(),
          description: description(),
          album_type: fieldGuide() ? "bio" : "default",
          ...(coverId() ? { cover_asset_id: coverId()! } : {}),
        });
        props.onSaved();
      } else {
        const created = await createAlbum({
          album_name: name().trim(),
          description: description(),
          cover_asset_id: coverId() ?? undefined,
          album_type: fieldGuide() ? "bio" : undefined,
        });
        props.onSaved(created);
      }
      props.onClose();
    } catch (error) {
      failure.set(localizeAPIProblem(error, editing ? t("collections.albumForm.saveError") : t("collections.messages.createError")));
    } finally {
      busy.set(false);
    }
  }

  return (
    <Dialog
      open
      size={choosingCover() ? "lg" : "md"}
      scrollBody={!choosingCover()}
      dismissible={!busy()}
      closeLabel={t("common.close")}
      title={choosingCover() ? t("collections.createModal.coverPicker.title") : editing ? t("collections.albumForm.editTitle") : t("collections.newAlbum")}
      error={!choosingCover() && failure() ? failure() : undefined}
      onClose={() => (choosingCover() ? choosingCover.set(false) : props.onClose())}
      footer={
        choosingCover() ? (
          <Button label={t("common.back")} onPress={() => choosingCover.set(false)} />
        ) : (
          <View class="flex-row gap-2">
            <Button label={t("common.cancel")} disabled={busy()} onPress={props.onClose} />
            <Button
              variant="primary"
              label={editing ? t("collections.albumForm.save") : t("collections.createModal.actions.create")}
              pending={busy()}
              disabled={!canSubmit()}
              onPress={() => void submit()}
            />
          </View>
        )
      }
    >
      {choosingCover() ? (
        <View class="h-112 w-full">
          <AssetsWall
            query={{ filter: { types: ["PHOTO"] } }}
            onOpen={(browse, tile) => {
              const item = browse.item(tile);
              if (!item) return;
              coverId.set(getBrowseItemAsset(item).asset_id);
              choosingCover.set(false);
            }}
          />
        </View>
      ) : (
        <View class="gap-4">
          <Field
            label={t("collections.createModal.fields.name.label")}
            placeholder={t("collections.createModal.fields.name.placeholder")}
            value={name()}
            onChange={(value) => name.set(value)}
            onSubmit={() => void submit()}
            required
            autoFocus
          />
          <View class="gap-1.5">
            <FormLabel>{t("collections.createModal.fields.description.label")}</FormLabel>
            <TextArea
              label={t("collections.createModal.fields.description.label")}
              placeholder={t("collections.createModal.fields.description.placeholder")}
              value={description()}
              rows={3}
              onCommit={(value) => description.set(value)}
            />
          </View>
          <View class="gap-1.5">
            <FormLabel>{t("collections.createModal.fields.cover.label")}</FormLabel>
            <View class="flex-row items-center gap-3">
              <View class="size-20 shrink-0 overflow-hidden rounded-sm bg-bg-sunken">
                {coverId() ? <Image src={assetUrls.thumbnail(coverId()!, "medium")} accessibilityElementsHidden class="size-20" style={{ objectFit: "cover" }} /> : null}
              </View>
              <Button
                label={coverId() ? t("collections.createModal.fields.cover.change") : t("collections.createModal.fields.cover.choose")}
                onPress={() => choosingCover.set(true)}
              />
            </View>
            {/* web/'s Field hint under the cover. */}
            {!editing && !coverId() ? <Text class="text-xs text-fg-muted">{t("collections.createModal.fields.cover.requiredHint")}</Text> : null}
          </View>
          <Switch
            label={t("collections.createModal.fields.bioAlbum.label")}
            description={t("collections.createModal.fields.bioAlbum.hint")}
            checked={fieldGuide()}
            onChange={(value) => fieldGuide.set(value)}
          />
        </View>
      )}
    </Dialog>
  );
}
