import { describe, expect, it } from "vite-plus/test";
import { isDuplicateResult, resolveResultStatus, summarizeUploadResults } from "./results";
import type { FileUploadSession, UploadProcessResult } from "./types";

describe("upload process results", () => {
  it("classifies duplicate, processing, and failed results", () => {
    const result = (fields: Partial<UploadProcessResult>): UploadProcessResult => ({
      success: true,
      content_hash: "hash",
      ...fields,
    });
    expect(isDuplicateResult(result({ status: "duplicate" }))).toBe(true);
    expect(resolveResultStatus(result({ status: "duplicate" }))).toBe("duplicate");
    expect(resolveResultStatus(result({ receipt_id: "receipt" }))).toBe("processing");
    expect(resolveResultStatus(result({ success: false }))).toBe("failed");
  });

  it("keeps duplicate files out of the uploaded count", () => {
    const file = new File(["photo"], "photo.jpg");
    const session: FileUploadSession = {
      file,
      sessionId: "session-1",
      hash: "hash-1",
      shouldUseChunks: false,
    };
    const duplicate: UploadProcessResult = {
      success: true,
      file_name: file.name,
      content_hash: "hash-1",
      status: "duplicate",
    };
    const failed: UploadProcessResult = {
      success: false,
      file_name: "broken.jpg",
      content_hash: "hash-2",
      localError: "network error",
    };

    const summary = summarizeUploadResults(
      [duplicate, failed],
      new Map([
        [duplicate, session],
        [failed, session],
      ]),
      file,
      "Upload failed",
    );

    expect(summary.uploaded).toEqual([]);
    expect(summary.duplicates).toEqual([file.name]);
    expect(summary.failed).toEqual([{ name: "broken.jpg", error: "network error", file }]);
  });
});
