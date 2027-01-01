// The two looks the app is drawn in. A look is a theme file (theme.json is
// Lumi's, themes/light-table.json Light Table's) and the few parts that are
// built differently: the components here and in src/ ask `isLumi()`.
import { signal } from "nsh";

export type Look = "lumi" | "light-table";

/** The look on screen. `src/lib/preferences.ts` sets it together with its theme. */
export const look = signal<Look>("lumi");
export const isLumi = () => look() === "lumi";

/**
 * The face of a heading in the app's own words. Lumi's is rounded and has one
 * weight; it is cut to the characters those headings use, so a name a person
 * gave (`named`: an album, a share) keeps the body face.
 */
export const headingFace = (named?: boolean) => (named ? "font-semibold" : `font-(family-name:--font-heading) ${isLumi() ? "font-normal" : "font-semibold"}`);

/** A part of the app, as the sidebar groups it. In Lumi each has its own blade of the icon's fan. */
export type Part = "assets" | "explore" | "collections" | "music" | "lumi" | "system";

/** A part's colours: its ground, the words and the icon on it, and its icon at rest in the sidebar. */
export const partClass: Record<Part, { ground: string; ink: string; icon: string; rest: string }> = {
  assets: { ground: "bg-part-assets", ink: "text-part-assets-fg", icon: "text-part-assets-icon", rest: "text-part-assets-rest" },
  explore: { ground: "bg-part-explore", ink: "text-part-explore-fg", icon: "text-part-explore-icon", rest: "text-part-explore-rest" },
  collections: { ground: "bg-part-collections", ink: "text-part-collections-fg", icon: "text-part-collections-icon", rest: "text-part-collections-rest" },
  music: { ground: "bg-part-music", ink: "text-part-music-fg", icon: "text-part-music-icon", rest: "text-part-music-rest" },
  lumi: { ground: "bg-part-lumi", ink: "text-part-lumi-fg", icon: "text-part-lumi-icon", rest: "text-part-lumi-rest" },
  system: { ground: "bg-part-system", ink: "text-part-system-fg", icon: "text-part-system-icon", rest: "text-part-system-rest" },
};
