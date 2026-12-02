import { describe, expect, it, vi } from "vitest";
import { page, userEvent } from "vitest/browser";
import { render } from "vitest-browser-react";
import { useState } from "react";
import { AgentComposer, defaultAgentStrings, type IslandMention } from "@lumilio/ui";

const modes = [
  { id: "curate", label: "Curate", description: "Pick the best photos" },
  { id: "review", label: "Review", description: "Look back" },
];
const mentionOptions: IslandMention[] = [
  { id: "album:42", kind: "album", kindLabel: "Album", label: "Trust Review" },
  { id: "person:7", kind: "person", kindLabel: "Person", label: "Ada" },
];

function Harness({
  state = "idle",
  disabled = false,
  onSubmit = () => {},
  onStop = () => {},
}: {
  state?: "idle" | "running" | "approval";
  disabled?: boolean;
  onSubmit?: (text: string, scope: { mode: string | null; mentions: string[] }) => void;
  onStop?: () => void;
}) {
  const [mode, setMode] = useState<string | null>(null);
  const [mentions, setMentions] = useState<IslandMention[]>([]);
  return (
    // The composer sits at the foot of the panel; the picker opens upwards.
    <div className="flex h-dvh flex-col justify-end p-3">
      <AgentComposer
        modes={modes}
        mode={mode}
        onModeChange={setMode}
        mentionOptions={mentionOptions}
        mentions={mentions}
        onMentionsChange={setMentions}
        state={state}
        disabled={disabled}
        onSubmit={(text) => onSubmit(text, { mode, mentions: mentions.map((m) => m.id) })}
        onStop={onStop}
      />
    </div>
  );
}

const box = () => page.getByRole("textbox", { name: defaultAgentStrings.composer });

describe("AgentComposer", () => {
  it("picks a mention and a mode from the keyboard, keeps them as chips, and sends them", async () => {
    const onSubmit = vi.fn();
    await render(<Harness onSubmit={onSubmit} />);

    await box().click();
    await userEvent.keyboard("@tru");
    await expect.element(page.getByRole("listbox")).toBeVisible();
    await userEvent.keyboard("{Enter}");
    await expect
      .element(page.getByRole("button", { name: defaultAgentStrings.removeChip("Trust Review") }))
      .toBeVisible();

    await userEvent.keyboard("/");
    await userEvent.keyboard("{ArrowDown}{Enter}");
    await expect
      .element(page.getByRole("button", { name: defaultAgentStrings.removeChip("Review") }))
      .toBeVisible();

    await userEvent.keyboard("Organize these{Enter}");
    expect(onSubmit).toHaveBeenCalledWith("Organize these", {
      mode: "review",
      mentions: ["album:42"],
    });
    await expect.element(box()).toHaveValue("");
  });

  it("closes the picker on Escape and removes the trigger it was composing", async () => {
    await render(<Harness />);

    await box().click();
    await userEvent.keyboard("find @ad");
    await expect.element(page.getByRole("listbox")).toBeVisible();
    await userEvent.keyboard("{Escape}");
    await expect.element(box()).toHaveValue("find ");
    await expect.poll(() => page.getByRole("listbox").elements().length).toBe(0);
  });

  it("does not send a half-typed trigger when its menu is empty", async () => {
    const onSubmit = vi.fn();
    await render(<Harness onSubmit={onSubmit} />);

    await box().click();
    await userEvent.keyboard("@zzz{Enter}");
    expect(onSubmit).not.toHaveBeenCalled();
  });

  it("turns Send into Stop while a run is active", async () => {
    const onStop = vi.fn();
    await render(<Harness state="running" onStop={onStop} />);

    await page.getByRole("button", { name: defaultAgentStrings.stop, exact: true }).click();
    expect(onStop).toHaveBeenCalled();
    expect(
      page.getByRole("button", { name: defaultAgentStrings.send, exact: true }).elements(),
    ).toHaveLength(0);
  });

  it("cannot be used while it is disabled", async () => {
    await render(<Harness disabled />);

    await expect.element(box()).toBeDisabled();
    await expect
      .element(page.getByRole("button", { name: defaultAgentStrings.pickMention, exact: true }))
      .toBeDisabled();
  });
});
