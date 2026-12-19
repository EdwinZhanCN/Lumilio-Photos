// web/'s Studio font faces (modules/rendering/fonts/fontFaces.ts), the same
// @fontsource 5.3.0 files, as `?url` imports: each ships with the app as an
// `asset:/` file and loads only when Studio registers it (registerFont), so the
// ~3.7 MB stays out of the first download. Only Studio's lazy chunk reaches
// this module. Chinese is the one-face `chinese-simplified` build, as in web/:
// the sliced build loads a slice only for characters in the DOM, which canvas
// text never triggers.
import outfit300 from "../../../node_modules/@fontsource/outfit/files/outfit-latin-300-normal.woff2?url";
import outfit400 from "../../../node_modules/@fontsource/outfit/files/outfit-latin-400-normal.woff2?url";
import outfit500 from "../../../node_modules/@fontsource/outfit/files/outfit-latin-500-normal.woff2?url";
import outfit700 from "../../../node_modules/@fontsource/outfit/files/outfit-latin-700-normal.woff2?url";
import jakarta300 from "../../../node_modules/@fontsource/plus-jakarta-sans/files/plus-jakarta-sans-latin-300-normal.woff2?url";
import jakarta400 from "../../../node_modules/@fontsource/plus-jakarta-sans/files/plus-jakarta-sans-latin-400-normal.woff2?url";
import jakarta500 from "../../../node_modules/@fontsource/plus-jakarta-sans/files/plus-jakarta-sans-latin-500-normal.woff2?url";
import jakarta700 from "../../../node_modules/@fontsource/plus-jakarta-sans/files/plus-jakarta-sans-latin-700-normal.woff2?url";
import jakarta800 from "../../../node_modules/@fontsource/plus-jakarta-sans/files/plus-jakarta-sans-latin-800-normal.woff2?url";
import jakarta400i from "../../../node_modules/@fontsource/plus-jakarta-sans/files/plus-jakarta-sans-latin-400-italic.woff2?url";
import jakarta700i from "../../../node_modules/@fontsource/plus-jakarta-sans/files/plus-jakarta-sans-latin-700-italic.woff2?url";
import inter400 from "../../../node_modules/@fontsource/inter/files/inter-latin-400-normal.woff2?url";
import inter500 from "../../../node_modules/@fontsource/inter/files/inter-latin-500-normal.woff2?url";
import inter700 from "../../../node_modules/@fontsource/inter/files/inter-latin-700-normal.woff2?url";
import playfair400 from "../../../node_modules/@fontsource/playfair-display/files/playfair-display-latin-400-normal.woff2?url";
import playfair700 from "../../../node_modules/@fontsource/playfair-display/files/playfair-display-latin-700-normal.woff2?url";
import playfair900 from "../../../node_modules/@fontsource/playfair-display/files/playfair-display-latin-900-normal.woff2?url";
import playfair400i from "../../../node_modules/@fontsource/playfair-display/files/playfair-display-latin-400-italic.woff2?url";
import playfair700i from "../../../node_modules/@fontsource/playfair-display/files/playfair-display-latin-700-italic.woff2?url";
import spaceMono400 from "../../../node_modules/@fontsource/space-mono/files/space-mono-latin-400-normal.woff2?url";
import spaceMono700 from "../../../node_modules/@fontsource/space-mono/files/space-mono-latin-700-normal.woff2?url";
import spaceMono400i from "../../../node_modules/@fontsource/space-mono/files/space-mono-latin-400-italic.woff2?url";
import caveat400 from "../../../node_modules/@fontsource/caveat/files/caveat-latin-400-normal.woff2?url";
import caveat700 from "../../../node_modules/@fontsource/caveat/files/caveat-latin-700-normal.woff2?url";
import notoSc400 from "../../../node_modules/@fontsource/noto-sans-sc/files/noto-sans-sc-chinese-simplified-400-normal.woff2?url";
import notoSc700 from "../../../node_modules/@fontsource/noto-sans-sc/files/noto-sans-sc-chinese-simplified-700-normal.woff2?url";
import notoSc900 from "../../../node_modules/@fontsource/noto-sans-sc/files/noto-sans-sc-chinese-simplified-900-normal.woff2?url";
import type { StudioFontFamily } from "./fonts";

export type FontFaceSource = {
  family: StudioFontFamily;
  weight: number;
  style: "normal" | "italic";
  url: string;
};

export const FONT_FACE_SOURCES: readonly FontFaceSource[] = [
  { family: "Outfit", weight: 300, style: "normal", url: outfit300 },
  { family: "Outfit", weight: 400, style: "normal", url: outfit400 },
  { family: "Outfit", weight: 500, style: "normal", url: outfit500 },
  { family: "Outfit", weight: 700, style: "normal", url: outfit700 },

  { family: "Plus Jakarta Sans", weight: 300, style: "normal", url: jakarta300 },
  { family: "Plus Jakarta Sans", weight: 400, style: "normal", url: jakarta400 },
  { family: "Plus Jakarta Sans", weight: 500, style: "normal", url: jakarta500 },
  { family: "Plus Jakarta Sans", weight: 700, style: "normal", url: jakarta700 },
  { family: "Plus Jakarta Sans", weight: 800, style: "normal", url: jakarta800 },
  { family: "Plus Jakarta Sans", weight: 400, style: "italic", url: jakarta400i },
  { family: "Plus Jakarta Sans", weight: 700, style: "italic", url: jakarta700i },

  { family: "Inter", weight: 400, style: "normal", url: inter400 },
  { family: "Inter", weight: 500, style: "normal", url: inter500 },
  { family: "Inter", weight: 700, style: "normal", url: inter700 },

  { family: "Playfair Display", weight: 400, style: "normal", url: playfair400 },
  { family: "Playfair Display", weight: 700, style: "normal", url: playfair700 },
  { family: "Playfair Display", weight: 900, style: "normal", url: playfair900 },
  { family: "Playfair Display", weight: 400, style: "italic", url: playfair400i },
  { family: "Playfair Display", weight: 700, style: "italic", url: playfair700i },

  { family: "Space Mono", weight: 400, style: "normal", url: spaceMono400 },
  { family: "Space Mono", weight: 700, style: "normal", url: spaceMono700 },
  { family: "Space Mono", weight: 400, style: "italic", url: spaceMono400i },

  { family: "Caveat", weight: 400, style: "normal", url: caveat400 },
  { family: "Caveat", weight: 700, style: "normal", url: caveat700 },

  { family: "Noto Sans SC", weight: 400, style: "normal", url: notoSc400 },
  { family: "Noto Sans SC", weight: 700, style: "normal", url: notoSc700 },
  { family: "Noto Sans SC", weight: 900, style: "normal", url: notoSc900 },
] as const;
