// The probe's stand-in for web/e2e/support/assets.ts's smokeAsset for the
// music spec: the pinned Bandcamp files (an AAC remaster's tracks 1 and 2 and
// the original FLAC's track 1) are stood in by tones ffmpeg writes with the
// same tags, over 190 s like the originals.
import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

export const PLAYBACK_START_TIMEOUT = 30_000;

const SOURCES: Record<string, { file: string; title: string; album: string; track: number; hz: number; codec: string[] }> = {
  "bandcamp-khoidauminh-remastered-01": { file: "01 Dark chamber.m4a", title: "Dark chamber", album: "Chambers (remastered) (public domain)", track: 1, hz: 220, codec: ["-c:a", "aac", "-b:a", "32k"] },
  "bandcamp-khoidauminh-remastered-02": { file: "02 Light chamber.m4a", title: "Light chamber", album: "Chambers (remastered) (public domain)", track: 2, hz: 330, codec: ["-c:a", "aac", "-b:a", "32k"] },
  "bandcamp-khoidauminh-chamber-01": { file: "01 Dark Chamber.flac", title: "Dark Chamber", album: "Chamber", track: 1, hz: 440, codec: ["-c:a", "flac", "-sample_fmt", "s16"] },
};

export function smokeAsset(id: string): string {
  const source = SOURCES[id];
  if (!source) throw new Error(`no stand-in for ${id}`);
  const dir = join(tmpdir(), "lumilio-probe-music");
  mkdirSync(dir, { recursive: true });
  const path = join(dir, source.file);
  if (!existsSync(path)) {
    execFileSync("ffmpeg", [
      "-loglevel", "error", "-y",
      "-f", "lavfi", "-i", `sine=frequency=${source.hz}:sample_rate=16000:duration=200`,
      "-ac", "1", ...source.codec,
      "-metadata", `title=${source.title}`, "-metadata", "artist=khoidauminh", "-metadata", "album_artist=khoidauminh",
      "-metadata", `album=${source.album}`, "-metadata", `track=${source.track}`,
      path,
    ]);
  }
  return path;
}
