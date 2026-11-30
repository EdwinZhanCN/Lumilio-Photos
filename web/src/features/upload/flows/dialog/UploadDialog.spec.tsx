import "@/styles/App.css";
import { describe, expect, it, vi } from "vite-plus/test";
import { userEvent } from "vite-plus/test/browser";
import { http, HttpResponse, worker } from "@test/msw";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import { WorkerProvider } from "@/contexts/WorkerProvider";
import { UploadProvider } from "../../state/UploadProvider.tsx";
import UploadTray from "../tray/UploadTray.tsx";
import UploadButton from "./UploadButton.tsx";

const target = (id: string, name: string, role: string, upload: object) => ({
  id,
  name,
  role,
  read: { allowed: true, reasons: [] },
  upload,
});

function serve() {
  const prechecks: Array<{ repository_id?: string; files?: unknown[] }> = [];
  worker.use(
    http.get("*/api/v1/storage/targets", () =>
      HttpResponse.json({
        targets: [
          target("repo-family", "Family", "primary", { allowed: true, reasons: [] }),
          target("repo-archive", "Archive", "additional", {
            allowed: false,
            reasons: ["low_space"],
          }),
        ],
      }),
    ),
    http.get("*/api/v1/assets/batch/config", () =>
      HttpResponse.json({ chunk_size: 8_388_608, max_concurrent: 2 }),
    ),
    // Everything is already here, so the job needs no transport and ends at once.
    http.post("*/api/v1/assets/precheck", async ({ request }) => {
      const body = (await request.json()) as { repository_id?: string; files?: unknown[] };
      prechecks.push(body);
      return HttpResponse.json({
        duplicate_count: body.files?.length ?? 0,
        results: (body.files ?? []).map(() => ({ duplicate: true })),
      });
    }),
  );
  return prechecks;
}

const render = () =>
  renderWithProviders(
    <WorkerProvider preload={["hash"]}>
      <UploadProvider>
        <UploadButton />
        <UploadTray />
      </UploadProvider>
    </WorkerProvider>,
  );

const fileInput = (): HTMLInputElement => {
  const input = document.querySelector<HTMLInputElement>(
    '[role="dialog"] input[type="file"][multiple]',
  );
  if (!input) throw new Error("the dialog has no file input");
  return input;
};

describe("upload dialog flow", () => {
  it("chooses a Repository and files, uploads at once, and leaves the record in the tray", async () => {
    const prechecks = serve();
    const screen = await render();

    // Nothing queued: no tray.
    expect(screen.getByRole("region", { name: t("upload.tray.label") }).elements()).toHaveLength(0);

    await screen.getByRole("button", { name: t("shell.upload") }).click();
    const dialog = screen.getByRole("dialog", { name: t("upload.dialog.title") });
    await expect.element(dialog).toBeVisible();
    // No files yet, so there is nothing to send.
    await expect
      .element(dialog.getByRole("button", { name: t("upload.dialog.action") }))
      .toBeDisabled();

    await userEvent.upload(fileInput(), new File(["abc"], "photo.jpg", { type: "image/jpeg" }));
    await expect
      .element(dialog.getByText(t("upload.dialog.staged", { count: 1, size: "3 Bytes" })))
      .toBeVisible();

    await dialog.getByRole("button", { name: t("upload.dialog.action") }).click();
    await vi.waitFor(() => expect(document.querySelector('[role="dialog"]')).toBeNull());

    await expect.element(screen.getByText(t("upload.tray.nothingSent"))).toBeVisible();
    await expect.element(screen.getByText(t("upload.tray.duplicates", { count: 1 }))).toBeVisible();
    expect(prechecks).toHaveLength(1);
    expect(prechecks[0]?.repository_id).toBe("repo-family");

    await screen.getByRole("button", { name: t("upload.tray.close") }).click();
    expect(screen.getByRole("region", { name: t("upload.tray.label") }).elements()).toHaveLength(0);
  });

  it("explains a Repository that will not take uploads, inside the dialog", async () => {
    serve();
    const screen = await render();
    await screen.getByRole("button", { name: t("shell.upload") }).click();
    const dialog = screen.getByRole("dialog", { name: t("upload.dialog.title") });

    await dialog.getByRole("combobox").click();
    await screen.getByRole("option", { name: "Archive" }).click();

    await expect.element(dialog.getByText(t("upload.blocked.lowSpace"))).toBeVisible();
    await userEvent.upload(fileInput(), new File(["abc"], "photo.jpg", { type: "image/jpeg" }));
    await expect
      .element(dialog.getByRole("button", { name: t("upload.dialog.action") }))
      .toBeDisabled();
  });

  it("leaves out files whose format is not supported and says so", async () => {
    serve();
    const screen = await render();
    await screen.getByRole("button", { name: t("shell.upload") }).click();
    const dialog = screen.getByRole("dialog", { name: t("upload.dialog.title") });

    await userEvent.upload(fileInput(), [
      new File(["a"], "photo.jpg", { type: "image/jpeg" }),
      new File(["b"], "notes.txt", { type: "text/plain" }),
    ]);
    await expect.element(dialog.getByText(t("upload.dialog.leftOut", { count: 1 }))).toBeVisible();
  });
});
