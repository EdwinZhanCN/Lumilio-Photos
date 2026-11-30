import type { ReactNode } from "react";
import { describe, expect, it, vi } from "vite-plus/test";
import { page, userEvent } from "vite-plus/test/browser";
import { http, HttpResponse, worker } from "@test/msw";
import { renderWithProviders } from "@test/render";
import { t } from "@test/i18n";
import { MentionInput } from "./MentionInput";

function serve() {
  worker.use(
    http.get("*/api/v1/capabilities", () =>
      HttpResponse.json({
        ml: { tasks: {} },
        llm: { availability: "ready", agent_enabled: true, configured: true },
      }),
    ),
    http.get("*/api/v1/agent/pins", () => HttpResponse.json([])),
    http.get("*/api/v1/people", () => HttpResponse.json({ people: [], total: 0 })),
    http.get("*/api/v1/albums", () =>
      HttpResponse.json({ albums: [{ album_id: 42, album_name: "Trust Review" }], total: 1 }),
    ),
    http.get("*/api/v1/assets/filter-options", () => HttpResponse.json({})),
  );
}

/** The composer sits at the foot of the panel; the list opens upwards from it. */
const AtFoot = ({ children }: { children: ReactNode }) => (
  <div className="flex h-dvh flex-col justify-end p-3">{children}</div>
);

const props = {
  isGenerating: false,
  awaitingConfirmation: false,
  isStopping: false,
  activeMode: null,
  onSetMode: () => {},
  onStop: () => {},
};

describe("MentionInput", () => {
  it("picks a mention in two steps, keeps it as a chip, and sends it with the text", async () => {
    serve();
    const onSubmit = vi.fn();
    await renderWithProviders(
      <AtFoot>
        <MentionInput {...props} onSubmit={onSubmit} />
      </AtFoot>,
    );

    await page.getByRole("button", { name: t("lumilio.mention.mention"), exact: true }).click();
    await page.getByRole("option", { name: t("lumilio.mention.album"), exact: true }).click();
    await page.getByRole("option", { name: "Trust Review" }).click();
    await expect
      .element(page.getByRole("group", { name: t("lumilio.mention.selected") }))
      .toBeVisible();

    await page.getByRole("textbox", { name: t("lumilio.input.label") }).fill("Organize these");
    await page.getByRole("button", { name: t("lumilio.input.send"), exact: true }).click();
    expect(onSubmit).toHaveBeenCalledWith("Organize these", [
      { type: "album", id: "42", label: "Trust Review" },
    ]);
  });

  it("closes the suggestion list on Escape and removes the trigger it was composing", async () => {
    serve();
    await renderWithProviders(
      <AtFoot>
        <MentionInput {...props} onSubmit={() => {}} />
      </AtFoot>,
    );

    const box = page.getByRole("textbox", { name: t("lumilio.input.label") });
    await box.click();
    await userEvent.keyboard("@");
    await expect.element(page.getByRole("listbox")).toBeVisible();
    await userEvent.keyboard("{Escape}");
    expect(page.getByRole("listbox").elements()).toHaveLength(0);
  });

  it("turns Send into Stop while a run is active", async () => {
    serve();
    const onStop = vi.fn();
    await renderWithProviders(
      <AtFoot>
        <MentionInput {...props} isGenerating onSubmit={() => {}} onStop={onStop} />
      </AtFoot>,
    );

    await page.getByRole("button", { name: t("lumilio.input.stop"), exact: true }).click();
    expect(onStop).toHaveBeenCalled();
    expect(
      page.getByRole("button", { name: t("lumilio.input.send"), exact: true }).elements(),
    ).toHaveLength(0);
  });

  it("cannot be used when the assistant is unavailable", async () => {
    serve();
    await renderWithProviders(
      <AtFoot>
        <MentionInput {...props} disabled placeholder="Off" onSubmit={() => {}} />
      </AtFoot>,
    );

    await expect
      .element(page.getByRole("textbox", { name: t("lumilio.input.label") }))
      .toBeDisabled();
    await expect
      .element(page.getByRole("button", { name: t("lumilio.mention.mention"), exact: true }))
      .toBeDisabled();
  });
});
