import { describe, expect, it } from "vite-plus/test";
import { partitionFiles } from "./intake.ts";

describe("partitionFiles", () => {
  it("separates supported formats from the rest, keeping order", () => {
    const photo = new File(["a"], "a.jpg");
    const note = new File(["b"], "notes.txt");
    const video = new File(["c"], "clip.mp4");
    const bare = new File(["d"], "README");
    const { accepted, rejected } = partitionFiles([photo, note, video, bare]);
    expect(accepted).toEqual([photo, video]);
    expect(rejected).toEqual([note, bare]);
  });
});
