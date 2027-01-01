// Who can open a share link of this computer's own Server.
import { t } from "nsh/i18n";
import { Alert } from "lumilio-ui";
import { connection, localServer, readLocalServer } from "../connection";

/** Says so while links lead nowhere, or only within the local network. */
export function LinkReach() {
  if (connection()?.local) void readLocalServer();
  return (
    <If when={connection()?.local}>
      <Alert tone="warning">{localServer()?.shared ? t("share.create.localNetworkOnly") : t("share.create.thisComputerOnly")}</Alert>
    </If>
  );
}
