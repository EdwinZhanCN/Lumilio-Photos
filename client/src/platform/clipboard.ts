// Clipboard through nsh's own module, on every platform.
import { Clipboard } from "nsh";

export async function copyText(text: string): Promise<boolean> {
  return (await Clipboard.writeText(text)) === "written";
}
