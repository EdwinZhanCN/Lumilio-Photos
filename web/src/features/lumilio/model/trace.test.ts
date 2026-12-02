import { describe, expect, it } from "vite-plus/test";
import type { ChatMessage, ConfirmBlock, ToolBlock } from "./chatTypes";
import { islandTrace, panelStep, runningStep, type TraceCopy } from "./trace";

const copy: TraceCopy = {
  toolRunning: "Working on it.",
  toolDone: "Done.",
  toolFailed: "This step failed.",
  toolCancelled: "Stopped",
  emptyResult: "No matching assets",
  answer: "Answer",
  note: "Note",
  confirmLabel: "Confirm",
  approvalMessage: () => "Add 2 assets to this album?",
  failed: "Failed",
};

const tool = (block: Partial<ToolBlock>): ToolBlock => ({
  kind: "tool",
  id: "tool-1",
  executionId: "x",
  name: "find_assets",
  status: "success",
  ...block,
});

const confirm = (state: ConfirmBlock["state"]): ConfirmBlock => ({
  kind: "confirm",
  id: "confirm-1",
  state,
  interrupt: { InterruptContexts: [{ ID: "interrupt-1", IsRootCause: true }] },
});

const turn = (blocks: ChatMessage["blocks"]): ChatMessage => ({
  id: "m1",
  role: "assistant",
  blocks,
});

describe("islandTrace", () => {
  it("reads text before the last block as a note and the final text as the answer", () => {
    const trace = islandTrace(
      turn([
        { kind: "text", id: "t1", markdown: "Looking." },
        tool({ message: "Found 3 assets", refId: "r", count: 3 }),
        { kind: "text", id: "t2", markdown: "Three." },
      ]),
      copy,
    );
    expect(trace.map((step) => [step.kind, step.label, step.status, step.meta])).toEqual([
      ["think", "Note", "done", undefined],
      ["tool", "find_assets", "done", "3"],
      ["answer", "Answer", "done", undefined],
    ]);
    expect(trace[1].body).toBe("Found 3 assets");
  });

  it("keys an approval by its interrupt and keeps a failed one answerable", () => {
    const [pending] = islandTrace(turn([confirm("failed")]), copy);
    expect(pending).toMatchObject({
      id: "interrupt-1",
      kind: "approval",
      status: "pending",
      approval: { title: "Add 2 assets to this album?" },
    });
    expect(islandTrace(turn([confirm("committed")]), copy)[0].status).toBe("committed");
    expect(islandTrace(turn([confirm("submitting_approval")]), copy)[0].status).toBe("running");
  });

  it("has nothing to show for a user turn", () => {
    expect(islandTrace({ id: "u", role: "user", blocks: [] }, copy)).toEqual([]);
  });

  it("names the running tool by its summary, not its internal name", () => {
    const message = turn([tool({ status: "running" })]);
    const step = runningStep(islandTrace(message, copy), message, copy);
    expect(step).toMatchObject({ label: "Working on it.", status: "running", meta: undefined });
  });
});

describe("panelStep", () => {
  it("says an empty result plainly and opens a failure's hint", () => {
    expect(panelStep(tool({ refId: "r", count: 0 }), copy)).toMatchObject({
      label: "No matching assets",
      status: "warning",
      meta: undefined,
    });
    expect(
      panelStep(
        tool({
          status: "error",
          error: { code: "x", message: "Search failed", hint: "Try a wider range." },
        }),
        copy,
      ),
    ).toMatchObject({
      label: "Search failed",
      status: "failed",
      body: "Try a wider range.",
      params: [{ key: "code", value: "x" }],
    });
  });
});
