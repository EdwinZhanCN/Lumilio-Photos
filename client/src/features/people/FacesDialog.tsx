// web/'s PersonFacesDialog: this person's faces, any of them chosen, then Set
// as cover (one face), Move to another person (PersonPicker), or Remove from
// this person (confirmed). A face without a crop says so.
import { Image, Scroll, signal, Text, View, windowSize } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, Icon, Pressable, Spinner } from "lumilio-ui";
import { motion } from "lumilio-ui/motion";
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
  const load = () =>
    void personFaces(props.personId).then(
      (list) => faces.set(list),
      () => failed.set(true),
    );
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
        footer={<Button label={t("common.close")} onPress={props.onClose} />}
      >
        <View class="gap-4">
          <If when={failure()}>
            <Alert tone="danger">{failure()}</Alert>
          </If>
          {/* web/'s bar: the count, then the three actions, disabled until a face is chosen. */}
          <View class="min-h-8 flex-row flex-wrap items-center gap-2">
            <Text role="status" accessibilityLiveRegion="polite" class="mr-auto text-sm text-fg-muted">
              {tn("people.faces.selectedCount", selected().length)}
            </Text>
            <Button
              size="sm"
              variant="ghost"
              leadingIcon="lucide/star"
              label={t("people.faces.setCover")}
              disabled={selected().length !== 1}
              onPress={() => void run(() => setPersonCover(props.personId, selected()[0]!), t("people.cover.success"), t("people.cover.error"))}
            />
            <Button
              size="sm"
              variant="ghost"
              leadingIcon="lucide/user-round-cog"
              label={t("people.faces.move")}
              disabled={selected().length === 0}
              onPress={() => {
                target.set([]);
                step.set("move");
              }}
            />
            <Button size="sm" variant="ghost" leadingIcon="lucide/user-round-x" label={t("people.faces.remove")} disabled={selected().length === 0} onPress={() => step.set("remove")} />
          </View>
          <If when={!failed()} else={<Alert tone="danger">{t("people.faces.loadError")}</Alert>}>
            <If when={faces() !== null} else={<Spinner label={t("common.loading")} />}>
              <If when={(faces()?.length ?? 0) > 0} else={<Text class="text-sm text-fg-muted">{t("people.faces.empty")}</Text>}>
                <Scroll class="max-h-96">
                  <View
                    web={{ element: "ul" }}
                    accessibilityLabel={t("people.faces.title")}
                    style={{ display: "grid", gridTemplateColumns: `repeat(${windowSize().width >= 640 ? 6 : 4}, minmax(0, 1fr))`, gap: 8 }}
                  >
                    <Each of={faces() ?? []} key={(face) => String(face.face_id)}>
                      {(face) => {
                        const chosen = () => selected().includes(face().face_id);
                        return (
                          <View web={{ element: "li" }} class="relative">
                            <Pressable
                              label={face().is_representative ? t("people.faces.coverFace", { id: face().face_id }) : t("people.faces.face", { id: face().face_id })}
                              pressed={chosen()}
                              onPress={() => toggle(face().face_id)}
                              class={`w-full items-center justify-center overflow-hidden rounded-sm bg-bg-sunken ${motion.transform} ${chosen() ? "scale-[0.94] outline-2 outline-accent" : ""}`}
                              style={{ aspectRatio: 1 }}
                            >
                              <If when={face().has_crop} else={<Text class="text-xs text-fg-subtle">{t("people.faces.missingCrop")}</Text>}>
                                <Image src={assetUrls.faceCrop(props.personId, face().face_id)} accessibilityElementsHidden style={{ width: "100%", height: "100%", objectFit: "cover" }} />
                              </If>
                            </Pressable>
                            <If when={face().is_representative}>
                              <View class="absolute left-1 top-1 text-on-media" style={{ pointerEvents: "none" }}>
                                <Icon name="lucide/star" size={14} />
                              </View>
                            </If>
                          </View>
                        );
                      }}
                    </Each>
                  </View>
                </Scroll>
              </If>
            </If>
          </If>
        </View>
      </Dialog>
      {step() === "move" ? (
        <Dialog
          open
          title={t("people.moveFace.bulkTitle")}
          description={t("people.moveFace.bulkDescription")}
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
