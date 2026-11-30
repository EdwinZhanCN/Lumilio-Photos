import { describe, expect, it, vi } from "vitest";
import { render } from "vitest-browser-react";
import { Alert } from "@lumilio/ui";

describe("Alert", () => {
  it("is an alert for danger and a status for neutral", async () => {
    const screen = await render(
      <>
        <Alert tone="danger" title="Failed">
          Could not reach it.
        </Alert>
        <Alert tone="neutral">Just so you know.</Alert>
      </>,
    );
    await expect.element(screen.getByRole("alert")).toBeVisible();
    await expect.element(screen.getByText("Failed")).toBeVisible();
    await expect.element(screen.getByRole("status")).toBeVisible();
  });

  it("dismisses through its close button", async () => {
    const onDismiss = vi.fn();
    const screen = await render(
      <Alert tone="warning" onDismiss={onDismiss}>
        Heads up
      </Alert>,
    );
    await screen.getByRole("button", { name: "Close" }).click();
    expect(onDismiss).toHaveBeenCalledTimes(1);
  });
});
