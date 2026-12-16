import { describe, expect, test as it } from "nsh/test";

import type { Asset } from "../../../lib/assets";
import { getAudioFacts, isAudio, isPhoto, isRawPhoto, isVideo } from "./mediaTypes";
import { assetFixture } from "../../../test/assets";

describe("asset media types", () => {
  it("prefers asset.type over MIME prefixes", () => {
    const asset = {
      type: "VIDEO",
      mime_type: "image/jpeg",
      specific_metadata: {},
    } as Asset;

    expect(isVideo(asset)).toBe(true);
    expect(isPhoto(asset)).toBe(false);
    expect(isAudio(asset)).toBe(false);
  });

  it("falls back to MIME prefixes for legacy assets without type", () => {
    const asset = {
      type: "",
      mime_type: "audio/mpeg",
      specific_metadata: {},
    } as Asset;

    expect(isAudio(asset)).toBe(true);
    expect(isVideo(asset)).toBe(false);
    expect(isPhoto(asset)).toBe(false);
  });

  it("reads RAW state from specific metadata", () => {
    const asset = {
      type: "PHOTO",
      mime_type: "image/x-canon-cr3",
      specific_metadata: { is_raw: true },
    } as Asset;

    expect(isRawPhoto(asset)).toBe(true);
  });
});

describe("getAudioFacts", () => {
  it("prefers the track's tags to its file name", () => {
    expect(
      getAudioFacts(
        assetFixture({
          type: "AUDIO",
          original_filename: "04-cloudburst.mp3",
          specific_metadata: { title: "Cloudburst", artist: "Request", codec: "mp3" },
        }),
      ),
    ).toEqual({ title: "Cloudburst", artist: "Request", format: "MP3" });
  });

  it("falls back to the file name and its extension", () => {
    expect(
      getAudioFacts(
        assetFixture({
          type: "AUDIO",
          original_filename: "01-dark-chamber.flac",
          specific_metadata: {},
        }),
      ),
    ).toEqual({ title: "01-dark-chamber", artist: undefined, format: "FLAC" });
  });
});
