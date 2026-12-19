// The ML probe's assets: the music spec's tagged tones (e2e-music), and the
// pinned portraits people-merge needs, fetched by fetch-assets.mjs into the
// cache layout web/e2e/support/assets.ts reads (no git-lfs on the Radxa).
import { readFileSync } from "node:fs";
import path from "node:path";
export { PLAYBACK_START_TIMEOUT, smokeAsset } from "./music-assets";

const root = path.resolve(import.meta.dirname, "../../../..");
const lock: { revision: string } = JSON.parse(readFileSync(path.join(root, "assets.lock.json"), "utf8"));

export const PEOPLE_PROFILE = "demo";
export const PEOPLE_PERSON_A_ASSETS = ["landing-07-portrait-a", "landing-19-portrait-a-close", "landing-20-portrait-a-warm"] as const;
export const PEOPLE_PERSON_B_ASSETS = ["landing-08-portrait-b", "landing-21-portrait-b-close"] as const;

/** web/'s selectedProfileAsset, from fetch-assets.mjs's `<profile>` cache. */
export function selectedProfileAsset(profileName: string, id: string): string {
  const profileRoot = path.join(root, ".cache/lumilio-assets", lock.revision, profileName);
  const catalog: { assets: { id: string; path: string }[] } = JSON.parse(readFileSync(path.join(profileRoot, "assets.json"), "utf8"));
  const asset = catalog.assets.find((candidate) => candidate.id === id);
  if (!asset) throw new Error(`asset ${id} is not catalogued`);
  return path.join(profileRoot, asset.path);
}

/** web/'s uniqueJpeg: a comment segment makes the content unique, pixels unchanged. */
export function uniqueJpeg(sourcePath: string, markerText: string): Buffer {
  const source = readFileSync(sourcePath);
  const endOfImage = source.lastIndexOf(Buffer.from([0xff, 0xd9]));
  if (endOfImage < 0) throw new Error(`${sourcePath} is not a JPEG`);
  const marker = Buffer.from(markerText, "utf8");
  const markerLength = marker.length + 2;
  return Buffer.concat([source.subarray(0, endOfImage), Buffer.from([0xff, 0xfe, markerLength >> 8, markerLength & 0xff]), marker, source.subarray(endOfImage)]);
}

export const VIDEO_REGRESSION_PROFILE = "e2e";
export const VIDEO_REGRESSION_PHOTO_ASSET = "picsum-upload-124";
export const VIDEO_REGRESSION_DISABLED_ASSET = "immich-video-eiffel-tower";
export const VIDEO_REGRESSION_ASSETS = ["commons-video-ocean-waves", "commons-video-chameleon-flowers", "commons-video-mountain-landscape"] as const;

/** web/'s profileAsset, from fetch-assets.mjs's `<profile>` cache. */
export const profileAsset = selectedProfileAsset;
