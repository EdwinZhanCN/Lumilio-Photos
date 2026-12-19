import { describe, expect, test as it } from "nsh/test";
// Plain file-like objects: QuickJS has no DOM File, and the model reads only name, type and size.

import { validateFile } from "./validate-file";

describe("validateFile", () => {
  it("returns the canonical MIME type from the filename extension", () => {
    const file = { name: "photo.JPG", type: "video/mp4", size: 4 };

    const result = validateFile(file);

    expect(result.valid).toBe(true);
    expect(result.assetType).toBe("photo");
    expect(result.mimeType).toBe("image/jpeg");
    expect(result.isRAW).toBe(false);
  });

  it("marks RAW formats from the extension", () => {
    const file = { name: "capture.cr3", type: "", size: 4 };

    const result = validateFile(file);

    expect(result.valid).toBe(true);
    expect(result.assetType).toBe("photo");
    expect(result.mimeType).toBe("image/x-canon-cr3");
    expect(result.isRAW).toBe(true);
  });

  it("rejects unsupported extensions", () => {
    const file = { name: "notes.txt", type: "text/plain", size: 4 };

    const result = validateFile(file);

    expect(result.valid).toBe(false);
    expect(result.errorReason).toBe("Unsupported file extension: .txt");
  });
});
