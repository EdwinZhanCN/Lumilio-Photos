// What the user set for this computer's own Server: a preference on the
// device, given to the Server at each start.
import { t } from "nsh/i18n";
import type { LocalServerSettings } from "../../platform/desktop";
import { readPreference, writePreference } from "../../platform/storage";

const PREFERENCE = "localServer";
const LUMI_PORT = 50051;

export async function localSettings(): Promise<LocalServerSettings> {
  return { lan: false, lumenNodes: [], ...(await readPreference<Partial<LocalServerSettings>>(PREFERENCE, {})) };
}

export const keepLocalSettings = (settings: LocalServerSettings) => writePreference(PREFERENCE, settings);

/** `host:port` of a typed Lumi address, with Lumi's own port unless it has one; `null` when it is none. */
export function lumiNode(address: string): string | null {
  const text = address.trim();
  if (!text || /[\s/@?#]/.test(text)) return null;
  try {
    const url = new URL(`http://${text}`);
    // `port` is empty for HTTP's own, which is not Lumi's.
    const port = url.port || (/:0*80$/.test(text) ? 80 : LUMI_PORT);
    return url.hostname ? `${url.hostname}:${port}` : null;
  } catch {
    return null;
  }
}

const failureCode = (detail: string) => /startup failure: (\w+)/.exec(detail)?.[1];
/** Whether the Server did not start because of the folder of its Default Storage Location. */
export const aboutLocation = (detail: string) => failureCode(detail)?.startsWith("default_storage_") === true;

/** Why the Server did not start, in the user's words; `null` when only its own output says it. */
export function startFailureReason(detail: string): string | null {
  switch (failureCode(detail)) {
    case "catalog_foreign":
      return t("connection.startFailure.catalogForeign");
    case "catalog_newer":
      return t("connection.startFailure.catalogNewer");
    case "default_storage_migration_rejected":
      return t("connection.startFailure.locationRejected");
    case "default_storage_unavailable":
      return t("connection.startFailure.locationUnavailable");
    default:
      return null;
  }
}

export const text = (error: unknown) => (error instanceof Error ? error.message : String(error));
