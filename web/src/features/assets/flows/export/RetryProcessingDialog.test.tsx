import { describe, expect, it } from "vite-plus/test";
import { http, HttpResponse, worker } from "@test/msw";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import { RetryProcessingDialog } from "./RetryProcessingDialog";
import { useAssetReprocess } from "./useAssetReprocess";
import { assetFixture } from "@test/assets";

const photo = assetFixture({ asset_id: "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", type: "PHOTO" });

function Harness() {
  const controller = useAssetReprocess(photo);
  return (
    <>
      <button type="button" onClick={() => controller.setOpen(true)}>
        open retry
      </button>
      <RetryProcessingDialog controller={controller} />
    </>
  );
}

describe("RetryProcessingDialog", () => {
  it("cannot submit until a task is chosen, and closes after a successful submit", async () => {
    let body: unknown;
    worker.use(
      http.post("*/api/v1/assets/:id/reprocess", async ({ request }) => {
        body = await request.json();
        return HttpResponse.json({});
      }),
    );
    const screen = await renderWithProviders(<Harness />);
    await screen.getByRole("button", { name: "open retry" }).click();
    const submit = screen.getByRole("button", { name: t("exportModal.submitRetry") });
    await expect.element(submit).toBeDisabled();
    await screen.getByRole("checkbox", { name: t("exportModal.forceFullRetry") }).click();
    await submit.click();
    await expect.poll(() => body).toEqual({ tasks: [], force_full_retry: true });
    await expect
      .element(screen.getByRole("dialog", { name: t("exportModal.retryTitle") }))
      .not.toBeInTheDocument();
  });

  it("shows a failure inside the dialog and stays open for another try", async () => {
    worker.use(
      http.post("*/api/v1/assets/:id/reprocess", () =>
        HttpResponse.json({ message: "fixture failure" }, { status: 500 }),
      ),
    );
    const screen = await renderWithProviders(<Harness />);
    await screen.getByRole("button", { name: "open retry" }).click();
    await screen.getByRole("checkbox", { name: t("exportModal.forceFullRetry") }).click();
    await screen.getByRole("button", { name: t("exportModal.submitRetry") }).click();
    await expect.element(screen.getByRole("alert")).toBeVisible();
    await expect
      .element(screen.getByRole("dialog", { name: t("exportModal.retryTitle") }))
      .toBeVisible();
    await expect
      .element(screen.getByRole("button", { name: t("exportModal.submitRetry") }))
      .toBeEnabled();
  });
});
