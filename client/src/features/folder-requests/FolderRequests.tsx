// The question a folder request from elsewhere puts to the person at this
// computer. It covers whatever the window shows, signed in or not: the request
// was made by a signed-in administrator, and the answer is this computer's.
import { Text } from "nsh";
import { t } from "nsh/i18n";
import { Button } from "lumilio-ui";
import { Dialog } from "lumilio-ui/overlays";
import { agree, asked, decline, requestSentence, watchRequests } from "./requests";

/** Mounted while the app runs this computer's Server. `show` brings the window to the front. */
export function FolderRequests(props: { show: () => void }) {
  void watchRequests(props.show).catch((error: unknown) => console.warn(String(error)));
  return (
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
              <Button variant="secondary" label={t("folderRequests.decline")} onPress={() => decline(props.show)} />
              <Button variant="primary" label={t("folderRequests.agree")} onPress={() => agree(props.show)} />
            </>
          }
        >
          <Text class="text-sm text-fg-muted">{t("folderRequests.hint")}</Text>
        </Dialog>
      )}
    </If>
  );
}
