// Test fixture for what the web host's workers do on the web and Rust does in
// a desktop app (NativeStudio.test.tsx): hashing a picked file, sampling and
// exporting a Studio edit, with what came back written out.
import { mount, platform, signal, Text, View } from "nsh";
import { Button } from "lumilio-ui";
import { FONT_FACE_SOURCES } from "../src/features/studio/fontFaces";
import { createTextLayer } from "../src/features/studio/layers";
import { exportDeveloped, sampleStudioInk } from "../src/platform/download";
import { pickFiles } from "../src/platform/files";
import { hashFile } from "../src/platform/hash";

const url = "http://localhost/photo";
const neutral = { exposure: 0, contrast: 0, highlights: 0, shadows: 0, whites: 0, blacks: 0, temperature: 0, tint: 0, vibrance: 0, saturation: 0, clarity: 0, sharpness: 0, noiseReduction: 0 };
const upright = { rotation: 0, flipHorizontal: false, flipVertical: false };

function App() {
  const answer = signal<unknown>("");
  const run = (work: () => Promise<unknown>) => () => {
    answer.set("waiting");
    work().then(
      (value) => answer.set({ value }),
      (error) => answer.set({ error: String((error as Error).message) }),
    );
  };
  const sample = (exposure: number) => () =>
    sampleStudioInk({ url, adjustments: { ...neutral, exposure }, crop: { x: 0, y: 0, width: 1, height: 1 }, ...upright, canvas: null, regions: [{ x: 0, y: 0, width: 1, height: 1 }] });
  const save = () =>
    exportDeveloped({
      url,
      filename: "photo.png",
      adjustments: neutral,
      ...upright,
      type: "image/png",
      layers: [createTextLayer({ text: "Hi", font: { family: "Space Mono", weight: 400, italic: false, size: 0.5, tracking: 0, lineHeight: 1.2 } })],
      fonts: FONT_FACE_SOURCES.map((face) => ({ ...face })),
    });
  return (
    <View class="flex-1 bg-bg">
      <Text class="text-fg">{`os=${platform.os}`}</Text>
      <Text class="text-fg">{`answer=${JSON.stringify(answer())}`}</Text>
      <Button label="Hash" onPress={run(async () => Promise.all((await pickFiles()).map(hashFile)))} />
      <Button label="Sample" onPress={run(sample(0))} />
      <Button label="Sample brighter" onPress={run(sample(1))} />
      <Button label="Export" onPress={run(save)} />
    </View>
  );
}

// No <Window>: nsh.json grants none to a desktop app yet.
mount(() => <App />);
