// The question a folder request from elsewhere puts to the person at this
// computer. It covers whatever the window shows, signed in or not: the request
// was made by a signed-in administrator, and the answer is this computer's.
import { Text, View } from "nsh";
import { t } from "nsh/i18n";
import { Alert, Button } from "lumilio-ui";
import { Dialog } from "lumilio-ui/overlays";
import { agree, asked, decline, requestSentence, unusable, watchRequests } from "./requests";

/** Mounted while the app runs this computer's Server. `show` brings the window to the front. */
export function FolderRequests(props: { show: () => void }) {
  // The crate looks again after any error, so the watch fails only when the app
  // ends under it.
  void watchRequests(props.show).catch(() => {});
  return (
    <View>
      <If when={asked()}>
        {(task) => (
          <Dialog
            open
            size="sm"
            dismissible={false}
            title={t("folderRequests.title")}
            description={requestSentence(task())}
            onClose={() => undefined}
            footer={
              <>
                <Button variant="secondary" label={t("folderRequests.decline")} onPress={() => decline(task(), props.show)} />
                <Button variant="primary" label={t("folderRequests.agree")} onPress={() => agree(task(), props.show)} />
              </>
            }
          >
            <Text class="text-sm text-fg-muted">{t("folderRequests.hint")}</Text>
          </Dialog>
        )}
      </If>
      <If when={asked() ? null : unusable()}>
        {(why) => (
          <Dialog
            open
            size="sm"
            title={t("folderRequests.unusable")}
            onClose={() => unusable.set(null)}
            footer={<Button variant="secondary" label={t("common.close")} onPress={() => unusable.set(null)} />}
          >
            <Alert tone="danger">{why()}</Alert>
          </Dialog>
        )}
      </If>
    </View>
  );
}
