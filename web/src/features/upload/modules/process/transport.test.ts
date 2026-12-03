import { describe, expect, it, vi } from "vite-plus/test";
import type { BatchUploadResult } from "@/lib/upload/types";
import { createUploadControl } from "./control.ts";
import { createUploadTransport, matchBatchUploadResult } from "./transport.ts";
import type { FileUploadSession } from "./types.ts";

const session = (name: string, sessionId: string, uploadSessionId?: string): FileUploadSession => ({
  file: new File(["x"], name),
  sessionId,
  uploadSessionId,
  hash: "hash",
  shouldUseChunks: false,
});

describe("matchBatchUploadResult", () => {
  it("matches by session_id even when file names collide", () => {
    const a = session("DSC_0001.JPG", "ui-a", "upload-a");
    const b = session("DSC_0001.JPG", "ui-b", "upload-b");
    const byId = new Map([
      ["upload-a", a],
      ["upload-b", b],
    ]);
    const byName = new Map<string, FileUploadSession[]>([["DSC_0001.JPG", [a, b]]]);

    const first: BatchUploadResult = {
      success: true,
      session_id: "upload-b",
      file_name: "DSC_0001.JPG",
      content_hash: "hash-b",
      receipt_id: "receipt-b",
    };
    expect(matchBatchUploadResult(first, byId, byName)).toBe(b);
    expect(byId.has("upload-b")).toBe(false);

    const second: BatchUploadResult = {
      success: true,
      session_id: "upload-a",
      file_name: "DSC_0001.JPG",
      content_hash: "hash-a",
      receipt_id: "receipt-a",
    };
    expect(matchBatchUploadResult(second, byId, byName)).toBe(a);
  });

  it("falls back to file_name when session_id is absent", () => {
    const only = session("photo.jpg", "ui-1");
    const byId = new Map([["ui-1", only]]);
    const byName = new Map<string, FileUploadSession[]>([["photo.jpg", [only]]]);
    const matched = matchBatchUploadResult(
      { success: true, file_name: "photo.jpg", content_hash: "hash", receipt_id: "receipt" },
      byId,
      byName,
    );
    expect(matched).toBe(only);
    expect(byId.size).toBe(0);
  });
});

describe("pausing and stopping a transport", () => {
  const harness = () => {
    const control = createUploadControl();
    const updateFileProgress = vi.fn();
    const batchUpload = vi.fn(() => Promise.resolve({ results: [] }));
    const transport = createUploadTransport({
      control,
      config: { maxConcurrentUploads: 1, chunkConcurrency: 1, chunkSize: 1024 },
      messages: { noResult: "no result", processFailed: "failed", uploadFailed: "failed" },
      localizeProblem: (_problem, fallback) => fallback,
      batchUpload,
      chunkedUpload: vi.fn(),
      updateFileProgress,
      setUploadProgress: vi.fn(),
    });
    return { control, transport, updateFileProgress, batchUpload };
  };

  it("sends no new file while paused, and sends it after resume", async () => {
    const { control, transport, batchUpload } = harness();
    control.pause();
    const sending = transport.uploadBatch([session("a.jpg", "ui-a")]);
    await new Promise((resolve) => setTimeout(resolve, 20));
    expect(batchUpload).not.toHaveBeenCalled();

    control.resume();
    await sending;
    expect(batchUpload).toHaveBeenCalledTimes(1);
  });

  it("marks files waiting behind a pause as stopped, not failed, when stopped", async () => {
    const { control, transport, batchUpload, updateFileProgress } = harness();
    control.pause();
    const sending = transport.uploadBatch([session("a.jpg", "ui-a")]);
    control.stop();
    await sending;

    expect(batchUpload).not.toHaveBeenCalled();
    expect(updateFileProgress).toHaveBeenCalledWith("ui-a", { status: "stopped", progress: 0 });
    expect(transport.getResult().results).toHaveLength(0);
  });

  it("treats an aborted request as stopped rather than failed", async () => {
    const { control, transport, batchUpload, updateFileProgress } = harness();
    batchUpload.mockRejectedValueOnce(new DOMException("Batch upload aborted", "AbortError"));
    await transport.uploadBatch([session("a.jpg", "ui-a")]);

    expect(control.signal.aborted).toBe(false);
    expect(updateFileProgress).toHaveBeenCalledWith("ui-a", { status: "stopped", progress: 0 });
    expect(transport.getResult().results).toHaveLength(0);
  });
});
