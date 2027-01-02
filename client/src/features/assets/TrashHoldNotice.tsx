// What happens to what is in the Trash: how long it can be restored, then
// web/'s TrashHoldNotice: trashed files inherited from a Repository opened,
// copied or restored here are held out of automatic deletion until the person
// decides; with a Repository in scope, all of them at once.
import { signal, Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button } from "lumilio-ui";
import { ConfirmDialog } from "lumilio-ui/overlays";
import { tn } from "../../lib/i18n";
import { onLibraryChange } from "../../lib/libraryVersion";
import { localizeAPIProblem } from "../../lib/problem";
import { api } from "../../lib/session";
import { toast } from "../../lib/toast";

export function TrashHoldNotice(props: { repositoryId?: string }) {
  const count = signal(0);
  /** Null until the Server says how many; the sentence then names no number. */
  const days = signal<number | null>(null);
  const confirming = signal(false);
  const load = () =>
    void api
      .GET("/api/v1/assets/trash-holds", { params: { query: props.repositoryId ? { repository_id: props.repositoryId } : {} } })
      // Unknown holds show no notice.
      .then(
        ({ data }) => {
          count.set(data?.count ?? 0);
          days.set(data?.retention_days ?? null);
        },
        () => {
          count.set(0);
          days.set(null);
        },
      );
  load();
  onLibraryChange(load);
  async function acceptAll() {
    try {
      const { data, error, response } = await api.POST("/api/v1/assets/accept-retention", { body: { repository_id: props.repositoryId, confirm: true } as never });
      if (!response.ok) throw error;
      confirming.set(false);
      toast(tn("assets.trash.holds.accepted", (data as { entries?: number } | undefined)?.entries ?? 0), { tone: "success" });
      load();
    } catch (failure) {
      toast(localizeAPIProblem(failure, t("assets.lifecycle.actionFailed")), { tone: "danger" });
    }
  }
  return (
    <>
      <Text class="text-sm text-fg-muted">{days() ? tn("assets.lifecycle.trashRetentionDays", days()!) : t("assets.lifecycle.trashRetention")}</Text>
      {count() > 0 ? (
        <View>
          <Alert
            title={tn("assets.trash.holds.title", count())}
            action={props.repositoryId ? <Button size="sm" label={t("assets.trash.holds.acceptAll")} onPress={() => confirming.set(true)} /> : undefined}
          >
            {t("assets.trash.holds.help")}
          </Alert>
          <ConfirmDialog
            open={confirming()}
            title={t("assets.trash.holds.acceptAll")}
            description={t("assets.trash.holds.acceptWarning")}
            confirmLabel={t("common.confirm")}
            cancelLabel={t("common.cancel")}
            onConfirm={() => void acceptAll()}
            onClose={() => confirming.set(false)}
          />
        </View>
      ) : null}
    </>
  );
}
