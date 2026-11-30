import { describe, expect, it } from "vite-plus/test";
import { filesFromEntries } from "./droppedFiles.ts";

const fileEntry = (name: string) => ({
  isFile: true,
  isDirectory: false,
  name,
  file: (resolve: (file: File) => void) => resolve(new File(["x"], name)),
});

const directoryEntry = (name: string, children: unknown[]) => {
  let served = false;
  return {
    isFile: false,
    isDirectory: true,
    name,
    createReader: () => ({
      readEntries: (resolve: (entries: unknown[]) => void) => {
        // The first call returns the children, the next an empty batch.
        resolve(served ? [] : children);
        served = true;
      },
    }),
  };
};

describe("filesFromEntries", () => {
  it("reads files and walks folders to any depth", async () => {
    const files = await filesFromEntries([
      fileEntry("a.jpg"),
      directoryEntry("trip", [fileEntry("b.jpg"), directoryEntry("day2", [fileEntry("c.jpg")])]),
    ] as never);
    expect(files.map((file) => file.name)).toEqual(["a.jpg", "b.jpg", "c.jpg"]);
  });

  it("returns nothing for an empty folder", async () => {
    expect(await filesFromEntries([directoryEntry("empty", [])] as never)).toEqual([]);
  });
});
