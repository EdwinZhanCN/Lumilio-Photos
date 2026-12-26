// Inter, the faces web/ loads (web/src/styles/App.css: @fontsource/inter 5.3.0,
// Latin, 400/500/600), from the same pinned package. An imported font is
// registered before the first frame (about 72 KB on the first screen);
// theme.json's `font-sans` names it, which makes it every text's default.
// Glyphs Inter lacks (CJK) fall back to the platform's fonts, as web/'s
// font stack does. An app ships only files inside its own directory, so the
// fonts are the app's: the lumilio-ui gallery keeps the system font.
import inter400 from "../node_modules/@fontsource/inter/files/inter-latin-400-normal.woff2";
import inter500 from "../node_modules/@fontsource/inter/files/inter-latin-500-normal.woff2";
import inter600 from "../node_modules/@fontsource/inter/files/inter-latin-600-normal.woff2";

// The rounded face of the Lumi look's headings (theme.json's `font-heading`),
// cut by scripts/heading-font.mjs to the characters those headings use.
import heading from "../assets/fonts/heading.woff2";

/** The families the fonts registered ("Inter" in three weights, "LumilioRound" in one). */
export const BUNDLED_FONTS: readonly string[] = [inter400, inter500, inter600, heading];
