import { describe, expect, it, vi } from "vitest";
import { page, userEvent } from "vitest/browser";
import { render } from "vitest-browser-react";
import { useState } from "react";
import {
  AgentIsland,
  defaultAgentStrings,
  type IslandPhase,
  type IslandTraceBlock,
} from "@lumilio/ui";

const approval: IslandTraceBlock = {
  id: "interrupt-1",
  kind: "approval",
  label: "Confirm",
  status: "pending",
  body: "",
  approval: { title: "Create album “Trip”?", detail: "", confirmLabel: "Confirm" },
};

describe("AgentIsland", () => {
  it("submits the search field on Enter", async () => {
    const onSubmitSearch = vi.fn();
    await render(<AgentIsland phase="search" onSubmitSearch={onSubmitSearch} />);

    await page.getByRole("searchbox", { name: defaultAgentStrings.search }).fill("red door");
    await userEvent.keyboard("{Enter}");
    expect(onSubmitSearch).toHaveBeenCalledWith("red door");
  });

  it("takes the width its caller gives instead of filling the row", async () => {
    const screen = await render(
      <div style={{ display: "flex", width: "1200px" }}>
        <AgentIsland phase="search" className="w-90 max-w-full" />
      </div>,
    );
    const root = screen.container.querySelector("div > div > div") as HTMLElement;
    expect(root.getBoundingClientRect().width).toBe(360);
  });

  it("is only a search field when the agent is unavailable", async () => {
    await render(<AgentIsland phase="search" agentAvailable={false} />);

    await expect.element(page.getByRole("searchbox")).toBeVisible();
    expect(
      page.getByRole("button", { name: defaultAgentStrings.activate }).elements(),
    ).toHaveLength(0);
  });

  it("turns into the prompt and sends a turn with its mode, then starts the next one free", async () => {
    const onSubmitPrompt = vi.fn();
    function Harness() {
      const [phase, setPhase] = useState<IslandPhase>("search");
      return (
        <AgentIsland
          phase={phase}
          onPhaseChange={setPhase}
          modes={[{ id: "curate", label: "Curate", description: "Pick the best" }]}
          onSubmitPrompt={onSubmitPrompt}
        />
      );
    }
    await render(<Harness />);

    await page.getByRole("button", { name: defaultAgentStrings.activate }).click();
    const prompt = page.getByRole("combobox", { name: defaultAgentStrings.prompt });
    await expect.element(prompt).toHaveFocus();
    await userEvent.keyboard("/cur{Enter}best of autumn{Enter}");
    expect(onSubmitPrompt).toHaveBeenCalledWith({
      prompt: "best of autumn",
      mode: "curate",
      mentions: [],
    });
    await expect
      .poll(
        () =>
          page.getByRole("button", { name: defaultAgentStrings.removeChip("Curate") }).elements()
            .length,
      )
      .toBe(0);
  });

  it("asks for the approval in place and answers with the step's id", async () => {
    const onApprove = vi.fn();
    await render(<AgentIsland phase="approval" blocks={[approval]} onApprove={onApprove} />);

    await expect.element(page.getByText("Create album “Trip”?")).toBeVisible();
    await page.getByRole("button", { name: "Confirm", exact: true }).click();
    expect(onApprove).toHaveBeenCalledWith("interrupt-1", true);
  });
});
