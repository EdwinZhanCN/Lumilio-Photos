// web/'s PersonFacesDialog: this person's faces, any of them chosen, then Set
// as cover (one face), Move to another person (PersonPicker), or Remove from
// this person (confirmed). A face without a crop says so.
import { Image, signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, Spinner } from "lumilio-ui";
import { ConfirmDialog, Dialog } from "lumilio-ui/overlays";
import { assetUrls } from "../../lib/assets";
import { tn } from "../../lib/i18n";
import { localizeAPIProblem } from "../../lib/problem";
import { toast } from "../../lib/toast";
import { moveFace, personFaces, removeFace, setPersonCover, type PersonFace } from "./api";
import { PersonPicker } from "./PersonPicker";

export function FacesDialog(props: { personId: number; onClose: () => void; onChanged: () => void }) {
  const faces = signal<PersonFace[] | null>(null);
  const failed = signal(false);
  const selected = signal<number[]>([]);
  const step = signal<"move" | "remove" | null>(null);
  const target = signal<number[]>([]);
  const failure = signal("");
  const load = () => void personFaces(props.personId).then((list) => faces.set(list), () => failed.set(true));
  load();
  async function run(action: () => Promise<unknown>, success: string, fallback: string) {
    failure.set("");
    try {
      await action();
      toast(success, { tone: "success" });
      selected.set([]);
      step.set(null);
      target.set([]);
      load();
      props.onChanged();
    } catch (error) {
      failure.set(localizeAPIProblem(error, fallback));
    }
  }
  const toggle = (id: number) => selected.set(selected().includes(id) ? selected().filter((face) => face !== id) : [...selected(), id]);
  return (
    <>
      <Dialog
        open
        title={t("people.faces.title")}
        description={faces() ? tn("people.faces.count", faces()!.length) : undefined}
        onClose={props.onClose}
        footer={<Button variant="ghost" label={t("common.close")} onPress={props.onClose} />}
      >
        <View class="gap-3">
          {failure() ? <Alert tone="danger">{failure()}</Alert> : null}
          {selected().length > 0 ? (
            <View class="flex-row flex-wrap items-center gap-2">
              <Text class="text-sm text-fg-muted">{tn("people.faces.selectedCount", selected().length)}</Text>
              <Button
                size="sm"
                label={t("people.faces.setCover")}
                disabled={selected().length !== 1}
                onPress={() => void run(() => setPersonCover(props.personId, selected()[0]!), t("people.cover.success"), t("people.cover.error"))}
              />
              <Button size="sm" label={t("people.faces.move")} onPress={() => step.set("move")} />
              <Button size="sm" variant="danger" label={t("people.faces.remove")} onPress={() => step.set("remove")} />
            </View>
          ) : null}
          {failed() ? (
            <Alert tone="danger">{t("people.faces.loadError")}</Alert>
          ) : faces() === null ? (
            <Spinner label={t("common.loading")} />
          ) : faces()!.length === 0 ? (
            <Text class="text-sm text-fg-muted">{t("people.faces.empty")}</Text>
          ) : (
            <View role="group" accessibilityLabel={t("people.faces.title")} class="max-h-96 flex-row flex-wrap gap-2">
              {faces()!.map((face) => (
                <View
                  role="checkbox"
                  accessibilityLabel={face.is_representative ? t("people.faces.coverFace", { id: face.face_id }) : t("people.faces.face", { id: face.face_id })}
                  accessibilityState={{ checked: selected().includes(face.face_id) }}
                  onPress={() => toggle(face.face_id)}
                  class={`size-20 items-center justify-center overflow-hidden rounded-md bg-bg-sunken ${selected().includes(face.face_id) ? "border-2 border-accent" : ""}`}
                >
                  {face.has_crop ? (
                    <Image src={assetUrls.faceCrop(props.personId, face.face_id)} accessibilityElementsHidden class="size-20" style={{ objectFit: "cover" }} />
                  ) : (
                    <Text class="text-xs text-fg-muted">{t("people.faces.missingCrop")}</Text>
                  )}
                </View>
              ))}
            </View>
          )}
        </View>
      </Dialog>
      {step() === "move" ? (
        <Dialog
          open
          title={t("people.moveFace.bulkTitle")}
          onClose={() => step.set(null)}
          footer={
            <View class="flex-row gap-2">
              <Button variant="ghost" label={t("common.cancel")} onPress={() => step.set(null)} />
              <Button
                variant="primary"
                label={t("people.moveFace.bulkConfirm")}
                disabled={!target()[0]}
                onPress={() =>
                  void run(
                    () => Promise.all(selected().map((faceId) => moveFace(props.personId, faceId, target()[0]!))),
                    tn("people.moveFace.bulkSuccess", selected().length),
                    t("people.moveFace.bulkError"),
                  )
                }
              />
            </View>
          }
        >
          <PersonPicker excludeId={props.personId} multi={false} selected={target()} onChange={(ids) => target.set(ids)} />
        </Dialog>
      ) : null}
      <ConfirmDialog
        open={step() === "remove"}
        destructive
        title={tn("people.removeFace.bulkTitle", selected().length)}
        description={t("people.removeFace.bulkDescription")}
        confirmLabel={t("people.removeFace.bulkConfirm")}
        cancelLabel={t("common.cancel")}
        onConfirm={() =>
          void run(() => Promise.all(selected().map((faceId) => removeFace(props.personId, faceId))), tn("people.removeFace.bulkSuccess", selected().length), t("people.removeFace.bulkError"))
        }
        onClose={() => step.set(null)}
      />
    </>
  );
}
