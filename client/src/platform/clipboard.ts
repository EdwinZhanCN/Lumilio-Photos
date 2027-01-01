// Clipboard through nsh's own module, on every platform.
import { Clipboard } from "nsh";

/** Whether the clipboard took `text`; a platform that does not say ("requested") counts as taken. */
export async function copyText(text: string): Promise<boolean> {
  return (await Clipboard.writeText(text)) !== "failed";
}
