// web/'s Edited (collections/flows/edited): the assets last opened or saved
// in Studio, as cover tiles that reopen them there. The Server keeps no list
// of edits, so this is the device's own record and the page says so; Clear
// list forgets it without touching the assets or their edits.
import { Image, signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Button, Empty, Heading, Spinner } from "lumilio-ui";
import { ConfirmDialog } from "lumilio-ui/overlays";
import { assetUrls } from "../../../lib/assets";
import { useBreadcrumbs } from "../../../lib/breadcrumbs";
import { effectiveLanguage } from "../../../lib/preferences";
import { clearRecentEdits, readRecentEdits, studioPath, type RecentEditRecord } from "../../studio";

export function EditedPage(props: { navigate: (path: string) => void }) {
  useBreadcrumbs(() => [{ label: t("collections.sections.utilities"), to: "/collections/utilities" }, { label: t("collections.utilities.edited.title") }]);
  const edits = signal<RecentEditRecord[] | null>(null);
  const confirming = signal(false);
  void readRecentEdits().then((list) => edits.set(list));
  const when = (iso: string) => new Intl.DateTimeFormat(effectiveLanguage(), { dateStyle: "medium", timeStyle: "short" }).format(new Date(iso));
  const title = t("collections.utilities.edited.title");
  return (
    <View class="flex-1 gap-4">
      <View class="flex-row items-center gap-3">
        <View class="flex-1 gap-0.5">
          <View class="flex-row items-baseline gap-2">
            <Heading level={1}>{title}</Heading>
            {edits()?.length ? <Text class="text-sm text-fg-muted">{String(edits()!.length)}</Text> : null}
          </View>
          <Text class="text-xs text-fg-muted">{t("collections.edited.facts")}</Text>
        </View>
        {edits()?.length ? <Button variant="ghost" size="sm" label={t("collections.edited.clear")} onPress={() => confirming.set(true)} /> : null}
      </View>
      {edits() === null ? (
        <Spinner label={t("common.loading")} />
      ) : edits()!.length === 0 ? (
        <Empty icon="edited" title={t("collections.edited.emptyTitle")} description={t("collections.edited.emptySentence")} />
      ) : (
        <View web={{ element: "ul" }} accessibilityLabel={title} class="flex-row flex-wrap gap-4">
          {edits()!.map((edit) => (
            <View web={{ element: "li" }}>
              <View role="link" accessibilityLabel={edit.name} onPress={() => props.navigate(studioPath(edit.assetId))} class="w-44 gap-1.5">
                <View class="size-44 overflow-hidden rounded-md bg-bg-sunken">
                  <Image src={assetUrls.thumbnail(edit.assetId, "medium")} accessibilityElementsHidden class="size-44" style={{ objectFit: "cover" }} />
                </View>
                <Text class="text-sm font-medium text-fg">{edit.name}</Text>
                <Text class="text-xs text-fg-muted">{when(edit.editedAt)}</Text>
              </View>
            </View>
          ))}
        </View>
      )}
      <ConfirmDialog
        open={confirming()}
        destructive
        title={t("collections.edited.clearTitle")}
        description={t("collections.edited.clearDescription")}
        confirmLabel={t("collections.edited.clearConfirm")}
        cancelLabel={t("common.cancel")}
        onConfirm={() => {
          void clearRecentEdits().then(() => edits.set([]));
          confirming.set(false);
        }}
        onClose={() => confirming.set(false)}
      />
    </View>
  );
}
