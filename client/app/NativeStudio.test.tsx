// Hashing and Studio's sampling and export in a desktop app: through the
// platform ports to the Rust crates and back. What the export draws is
// crates/studio-export's own tests'. With --target web the host's workers do
// all three, so these have nothing to check.
import { expect, open, test, type App } from "nsh/test";

/** A 12 by 8 BMP, all one grey: every byte is ASCII, as a stubbed body has to be. */
function greyBmp(level: number): string {
  const int = (value: number) => String.fromCharCode(value & 0x7f, value >> 8, 0, 0);
  const pixels = 12 * 8 * 3;
  if (((54 + pixels) & 0x80) !== 0 || (pixels & 0x80) !== 0) throw new Error("a size byte is not ASCII");
  return `BM${int(54 + pixels)}${int(0)}${int(54)}${int(40)}${int(12)}${int(8)}\u0001\0\u0018\0${int(0)}${int(pixels)}${int(0).repeat(4)}${String.fromCharCode(level).repeat(pixels)}`;
}

const line = (app: App, name: string) =>
  app
    .texts()
    .find((text) => text.startsWith(`${name}=`))!
    .slice(name.length + 1);

async function answer(app: App, press: string) {
  await app.press(`label:${press}`);
  await app.waitUntil(() => line(app, "answer").startsWith("{"));
  return JSON.parse(line(app, "answer")) as { value?: any; error?: string };
}

async function openNative(options: { body?: object; savePath?: string | null } = {}) {
  const asked: unknown[] = [];
  try {
    const app = await open("./NativeStudio.fixture.tsx", {
      platform: "macos",
      network: { "GET http://localhost/photo": options.body ?? { body: greyBmp(100) } },
      modules: {
        "nsh/desktop": {
          pickSavePath: (dialog: unknown) => {
            asked.push(dialog);
            return options.savePath === undefined ? "/dev/null" : options.savePath;
          },
        },
      },
    });
    return { app, asked };
  } catch (error) {
    if ((error as { code?: string }).code === "ERR_NSH_TEST_UNSUPPORTED") return null;
    throw error;
  }
}

test("a picked file hashes to its BLAKE3", async () => {
  const opened = await openNative();
  if (!opened) return;
  opened.app.onPick(() => [
    { name: "empty", data: new Uint8Array() },
    { name: "abc", data: new Uint8Array([97, 98, 99]) },
  ]);
  expect((await answer(opened.app, "Hash")).value).toEqual(["af1349b9f5f9a1a6a0404dea36dcc9499bcb25c9adc112b7cc9a93cae41f3262", "6437b3ac38465133ffb63b75273a8db548c558465d79db03fd359c6cd5bd9d85"]);
});

test("a preview is sampled as developed", async () => {
  const opened = await openNative();
  if (!opened) return;
  const [plain] = (await answer(opened.app, "Sample")).value;
  expect(Math.abs(plain - 100 / 255) < 0.005).toBe(true);
  // One stop: 100 is 0.127 linear, 0.254 is 138.
  const [brighter] = (await answer(opened.app, "Sample brighter")).value;
  expect(Math.abs(brighter - 138 / 255) < 0.005).toBe(true);
});

test("an export asks where to save and writes the photo there, its text in a bundled face", async () => {
  const opened = await openNative();
  if (!opened) return;
  const { value, error } = await answer(opened.app, "Export");
  expect(error).toBe(undefined);
  expect(opened.asked).toEqual([{ fileName: "photo.png" }]);
  expect(value.name).toBe("null");
  // A PNG's signature, header and end are 57 bytes without any pixels.
  expect(value.size > 57).toBe(true);
});

test("an export with no place chosen saves nothing; a photo the Server refuses fails", async () => {
  const cancelled = await openNative({ savePath: null });
  if (!cancelled) return;
  expect(await answer(cancelled.app, "Export")).toEqual({ value: null });
  const refused = await openNative({ body: { status: 403, body: "" } });
  expect(await answer(refused!.app, "Export")).toEqual({ error: "source: 403" });
});
