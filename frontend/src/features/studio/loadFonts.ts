// web/'s loadStudioFonts on nsh: Studio's bundled faces registered once, when
// Studio first opens (registerFont takes each face's `asset:/` URL). One face
// failing does not deny the others; a failed load is not cached, so opening
// Studio again retries. `fontsReady` turns true once every face settled, for
// text laid out before then to lay out again in its face.
import { registerFont, signal } from "nsh";
import { FONT_FACE_SOURCES } from "./fontFaces";

export const fontsReady = signal(false);
let loading: Promise<void> | null = null;

export function loadStudioFonts(): Promise<void> {
  loading ??= Promise.allSettled(FONT_FACE_SOURCES.map((face) => registerFont(face.url))).then((results) => {
    const failed = results.filter((result) => result.status === "rejected").length;
    if (failed === results.length) {
      loading = null;
      throw new Error("No Studio fonts could be loaded");
    }
    if (failed > 0) console.warn(`[studio] ${failed} font face(s) failed to load`);
    fontsReady.set(true);
  });
  return loading;
}
