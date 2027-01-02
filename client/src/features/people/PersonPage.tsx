// web/'s person page (PersonDetailsFlow): the person's wall (the Assets page
// in its person variant) under web/'s PageHeader: the avatar, the name edited
// in place (InlineEdit, a name is required), the person's asset count, one
// line of facts (hidden, or still unnamed), Review faces, and More actions:
// Share, Merge people, Hide from / Show in the people list. Review faces
// corrects faces (FacesDialog). A person that cannot be loaded keeps the
// header and says so where the wall would be.
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Button, Icon, IconButton, InlineEdit, Skeleton } from "lumilio-ui";
import { Avatar } from "lumilio-ui/controls";
import { Menu } from "lumilio-ui/overlays";
import { CollectionState } from "../../components/collection";
import { TablePage } from "../../components/page";
import { assetUrls } from "../../lib/assets";
import { useBreadcrumbs } from "../../lib/breadcrumbs";
import { onLibraryChange } from "../../lib/libraryVersion";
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
  const updatingHidden = signal(false);
  const dialog = signal<"faces" | "merge" | "share" | null>(null);
  const version = signal(0);
  const load = () => {
    failure.set("");
    void getPerson(props.personId).then(
      (value) => person.set(value),
      (error) => failure.set(localizeAPIProblem(error, t("people.details.loadError"))),
    );
  };
  load();
  onLibraryChange(load);
  const displayName = () => person()?.name || t("people.unnamed");
  useBreadcrumbs(() => [{ label: t("shell.nav.people"), to: "/collections/people" }, { label: displayName() }]);

  // web/'s rename: a refusal stays in the editor as its error.
  async function rename(next: string) {
    try {
      await patchPerson(props.personId, { name: next.trim() });
    } catch (error) {
      throw new Error(localizeAPIProblem(error, t("people.details.renameError")));
    }
    load();
  }
  async function toggleHidden() {
    if (!person() || updatingHidden()) return;
    const next = !person()!.is_hidden;
    updatingHidden.set(true);
    try {
      await patchPerson(props.personId, { is_hidden: next });
      toast(next ? t("people.hidden.hiddenToast") : t("people.hidden.unhiddenToast"), { tone: "success" });
      load();
    } catch (error) {
      toast(localizeAPIProblem(error, t("people.hidden.error")), { tone: "danger" });
    } finally {
      updatingHidden.set(false);
    }
  }
  const facts = () => (person()?.is_hidden ? t("people.details.hiddenSentence") : person() && !person()!.name ? t("people.details.unconfirmedHint") : null);

  // web/'s PageHeader: the avatar leads; the title is the name edited in place.
  const header = () => (
    <View web={{ element: "header" }} class="min-w-0 flex-row flex-wrap items-end gap-x-3 gap-y-2">
      <View class="shrink-0">
        <Avatar name={person()?.name ?? ""} src={person()?.has_cover ? assetUrls.personCover(props.personId) : undefined} size={64} />
      </View>
      <View class="min-w-40 flex-1 gap-0.5">
        <View class="min-w-0 flex-row items-center gap-2">
          <If when={person()} else={<Skeleton width={160} height={24} />}>
            <View class="-ml-2 w-72 max-w-full">
              <InlineEdit
                label={t("people.details.nameLabel")}
                value={person()?.name ?? ""}
                placeholder={t("people.details.renamePlaceholder")}
                validate={(next) => (next.trim() ? null : t("people.details.nameRequired"))}
                onCommit={rename}
              />
            </View>
          </If>
          <If when={typeof person()?.asset_count === "number"}>
            <Text class="shrink-0 tabular-nums text-sm text-fg-muted">{(person()?.asset_count ?? 0).toLocaleString()}</Text>
          </If>
        </View>
        <If when={facts()}>
          <Text class="text-sm text-fg-muted">{facts()!}</Text>
        </If>
      </View>
      <View class="max-w-full shrink-0 flex-row flex-wrap items-center gap-1.5">
        <Button variant="ghost" leadingIcon="lucide/scan-face" label={t("people.details.reviewFaces")} disabled={!person()} onPress={() => dialog.set("faces")} />
        <Menu
          trigger={<IconButton label={t("common.moreActions")} icon={<Icon name="lucide/ellipsis" />} disabled={!person()} onPress={() => undefined} />}
          items={[
            { id: "share", label: t("people.details.shareAction"), icon: "lucide/share-2" },
            { id: "merge", label: t("people.details.mergeAction"), icon: "lucide/merge" },
            {
              id: "hidden",
              label: person()?.is_hidden ? t("people.details.showAction") : t("people.details.hideAction"),
              icon: person()?.is_hidden ? "lucide/eye" : "lucide/eye-off",
              disabled: updatingHidden(),
            },
          ]}
          onSelect={(id) => (id === "hidden" ? void toggleHidden() : dialog.set(id as "merge" | "share"))}
        />
      </View>
    </View>
  );

  return (
    <View class="flex-1">
      <If
        when={!failure()}
        else={
          <TablePage header={header()}>
            <CollectionState status="error" empty={null} error={{ message: failure(), onRetry: load }} />
          </TablePage>
        }
      >
        <AssetsPage path={props.path} assetId={props.assetId} navigate={props.navigate} personId={props.personId} header={() => header()} />
      </If>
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
