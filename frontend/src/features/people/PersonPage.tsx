// web/'s person page (PersonDetailsFlow, first slice): the person's wall (the
// Assets page in its person variant) under a <header> with the avatar, the
// name (renamed in place), Review faces, and More actions: Share, Merge
// people, Hide from / Show in the people list. Review faces corrects faces
// (FacesDialog).
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button, Field, Icon, IconButton } from "lumilio-ui";
import { Avatar } from "lumilio-ui/controls";
import { Menu } from "lumilio-ui/overlays";
import { assetUrls } from "../../lib/assets";
import { localizeAPIProblem } from "../../lib/problem";
import { toast } from "../../lib/toast";
import { AssetsPage } from "../assets";
import { ShareDialog } from "../share";
import { getPerson, patchPerson, type Person } from "./api";
import { FacesDialog } from "./FacesDialog";
import { MergeDialog } from "./MergeDialog";

export function PersonPage(props: { personId: number; path: string; assetId?: string; navigate: (path: string, replace?: boolean) => void }) {
  const person = signal<Person | null>(null);
  const failure = signal("");
  const name = signal("");
  const nameError = signal("");
  const dialog = signal<"faces" | "merge" | "share" | null>(null);
  const version = signal(0);
  const load = () =>
    void getPerson(props.personId).then(
      (value) => {
        person.set(value);
        name.set(value.name ?? "");
      },
      (error) => failure.set(localizeAPIProblem(error, t("people.details.loadError"))),
    );
  load();
  const displayName = () => person()?.name || t("people.unnamed");

  async function rename() {
    const next = name().trim();
    if (!next) return nameError.set(t("people.details.nameRequired"));
    nameError.set("");
    if (next === (person()?.name ?? "")) return;
    try {
      await patchPerson(props.personId, { name: next });
      load();
    } catch (error) {
      nameError.set(localizeAPIProblem(error, t("people.details.renameError")));
    }
  }
  async function toggleHidden() {
    const next = !person()?.is_hidden;
    try {
      await patchPerson(props.personId, { is_hidden: next });
      toast(next ? t("people.hidden.hiddenToast") : t("people.hidden.unhiddenToast"), { tone: "success" });
      load();
    } catch (error) {
      toast(localizeAPIProblem(error, t("people.hidden.error")), { tone: "danger" });
    }
  }

  return (
    <View class="flex-1">
      {failure() ? (
        <Alert tone="danger" action={<Button size="sm" label={t("common.retry")} onPress={load} />}>{failure()}</Alert>
      ) : (
        <AssetsPage
          path={props.path}
          assetId={props.assetId}
          navigate={props.navigate}
          personId={props.personId}
          header={(total) =>
            <View web={{ element: "header" }} class="flex-1 flex-row items-center gap-3">
              <Avatar name={person()?.name ?? ""} src={person()?.has_cover ? assetUrls.personCover(props.personId) : undefined} size={48} />
              <View class="min-w-0 flex-1 gap-0.5">
                <View class="w-72">
                  <Field
                    label={t("people.details.nameLabel")}
                    placeholder={t("people.details.renamePlaceholder")}
                    value={name()}
                    error={nameError() || undefined}
                    onChange={(value) => name.set(value)}
                    onSubmit={() => void rename()}
                  />
                </View>
                {typeof total === "number" ? <Text class="text-sm text-fg-muted">{String(total)}</Text> : null}
                {person()?.is_hidden ? <Text class="text-xs text-fg-subtle">{t("people.details.hiddenSentence")}</Text> : null}
                {person() && !person()!.name ? <Text class="text-xs text-fg-subtle">{t("people.details.unconfirmedHint")}</Text> : null}
              </View>
              <Button variant="ghost" size="sm" label={t("people.details.reviewFaces")} disabled={!person()} onPress={() => dialog.set("faces")} />
              <Menu
                trigger={<IconButton size="sm" label={t("common.moreActions")} icon={<Icon name="lucide/ellipsis" />} disabled={!person()} onPress={() => undefined} />}
                items={[
                  { id: "share", label: t("people.details.shareAction") },
                  { id: "merge", label: t("people.details.mergeAction") },
                  { id: "hidden", label: person()?.is_hidden ? t("people.details.showAction") : t("people.details.hideAction") },
                ]}
                onSelect={(id) => (id === "hidden" ? void toggleHidden() : dialog.set(id as "merge" | "share"))}
              />
            </View>
          }
        />
      )}
      {dialog() === "faces" ? (
        <FacesDialog
          personId={props.personId}
          onClose={() => dialog.set(null)}
          onChanged={() => {
            load();
            version.set(version() + 1);
          }}
        />
      ) : null}
      {dialog() === "merge" ? (
        <MergeDialog
          personId={props.personId}
          name={displayName()}
          onClose={() => dialog.set(null)}
          onMerged={() => {
            load();
            version.set(version() + 1);
          }}
        />
      ) : null}
      {dialog() === "share" ? <ShareDialog source={{ kind: "person", ref: String(props.personId) }} defaultTitle={displayName()} onClose={() => dialog.set(null)} /> : null}
    </View>
  );
}
