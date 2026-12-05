import "@/styles/App.css";
import { describe, expect, it, vi } from "vite-plus/test";
import { http, HttpResponse, worker } from "@test/msw";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import { UploadContext, type UploadContextValue } from "../../state/context.ts";
import UploadDropTarget from "./UploadDropTarget.tsx";

function context(overrides: Partial<UploadContextValue> = {}): UploadContextValue {
  return {
    jobs: [],
    startUpload: vi.fn(),
    pauseJob: vi.fn(),
    resumeJob: vi.fn(),
    stopJob: vi.fn(),
    retryJob: vi.fn(),
    dismissJob: vi.fn(),
    dialogOpen: false,
    openDialog: vi.fn(),
    closeDialog: vi.fn(),
    state: { files: [], previews: [], isDragging: false },
    fileProgress: [],
    isProcessing: false,
    ...overrides,
  };
}

async function renderTarget(value: UploadContextValue) {
  worker.use(http.get("*/api/v1/storage/targets", () => HttpResponse.json({ targets: [] })));
  return renderWithProviders(
    <UploadContext.Provider value={value}>
      <UploadDropTarget>
        <p>The app</p>
      </UploadDropTarget>
    </UploadContext.Provider>,
  );
}

const withFiles = (...files: File[]) => {
  const transfer = new DataTransfer();
  files.forEach((file) => transfer.items.add(file));
  return transfer;
};

const fire = (type: string, dataTransfer: DataTransfer) =>
  document.body.dispatchEvent(
    new DragEvent(type, { dataTransfer, bubbles: true, cancelable: true }),
  );

describe("UploadDropTarget", () => {
  it("shows one quiet sentence only while files are dragged over the window", async () => {
    const screen = await renderTarget(context());
    const sentence = t("upload.drop.here");
    expect(screen.getByText(sentence).elements()).toHaveLength(0);

    const transfer = withFiles(new File(["a"], "a.jpg"));
    fire("dragenter", transfer);
    await expect.element(screen.getByText(sentence)).toBeVisible();

    fire("dragleave", transfer);
    await vi.waitFor(() => expect(screen.getByText(sentence).elements()).toHaveLength(0));
  });

  it("ignores a drag that carries text rather than files", async () => {
    const screen = await renderTarget(context());
    const transfer = new DataTransfer();
    transfer.setData("text/plain", "hello");
    fire("dragenter", transfer);
    expect(screen.getByText(t("upload.drop.here")).elements()).toHaveLength(0);
  });

  it("starts the upload at once on a drop, with no confirmation", async () => {
    const startUpload = vi.fn();
    await renderTarget(context({ startUpload }));
    const photo = new File(["a"], "a.jpg");
    fire("drop", withFiles(photo, new File(["b"], "notes.txt")));

    await vi.waitFor(() => expect(startUpload).toHaveBeenCalledTimes(1));
    expect(startUpload.mock.calls[0]?.[0]).toEqual([photo]);
  });

  it("starts nothing while the upload dialog is open", async () => {
    const startUpload = vi.fn();
    await renderTarget(context({ startUpload, dialogOpen: true }));
    fire("drop", withFiles(new File(["a"], "a.jpg")));
    await new Promise((resolve) => setTimeout(resolve, 50));
    expect(startUpload).not.toHaveBeenCalled();
  });
});
