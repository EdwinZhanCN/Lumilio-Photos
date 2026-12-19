import { describe, expect, test as it } from "nsh/test";
// Plain file-like objects: QuickJS has no DOM File, and the model reads only name, type and size.
import { partitionFiles } from "./intake";

describe("partitionFiles", () => {
  it("separates supported formats from the rest, keeping order", () => {
    const photo = { name: "a.jpg", type: "", size: 1 };
    const note = { name: "notes.txt", type: "", size: 1 };
    const video = { name: "clip.mp4", type: "", size: 1 };
    const bare = { name: "README", type: "", size: 1 };
    const { accepted, rejected } = partitionFiles([photo, note, video, bare]);
    expect(accepted).toEqual([photo, video]);
    expect(rejected).toEqual([note, bare]);
  });
});
