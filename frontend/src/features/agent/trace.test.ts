// A turn read as the steps both agent surfaces draw (web/'s trace.test.ts).
import { expect, test } from "nsh/test";
import type { Turn } from "./store";
import { approvalState, islandTrace, panelStep, runningStep, type TraceCopy } from "./trace";

const copy: TraceCopy = {
  toolRunning: "Working on it.",
  toolDone: "Done.",
  toolFailed: "This step failed.",
  toolCancelled: "Stopped",
  emptyResult: "No matching assets",
  answer: "Answer",
  confirmLabel: "Confirm",
  approvalMessage: (info) => String(info.message ?? ""),
};

const turn = (over: Partial<Turn>): Turn => ({
  id: 1,
  query: "q",
  mode: "free",
  mentions: [],
  dropped: [],
  text: "",
  status: "completed",
  receipts: [],
  tools: [],
  widgets: [],
  ...over,
});

test("tools, results, the paused action and the answer become steps in that order", () => {
  const trace = islandTrace(
    turn({
      tools: [
        { executionId: "a", name: "find_assets", status: "success", refId: "r1", count: 3 },
        { executionId: "b", name: "find_assets", status: "success", refId: "r2", count: 0 },
        { executionId: "c", name: "tag", status: "error", error: { code: "E1", message: "no", hint: "retry" } },
      ],
      widgets: [{ refId: "r1", widget: "asset_grid", title: "Beach", count: 3 }],
      confirm: { interrupt: { id: "int1", info: { effect_id: "ef1", message: "Add 3?" } }, state: "done", approved: true },
      receipts: [{ effect_id: "ef1", tool_name: "album_add", status: "committed", count: 3, message: "Added 3" }],
      text: "All set.",
    }),
    copy,
  );
  expect(trace.map((block) => [block.kind, block.label, block.status, block.meta ?? null])).toEqual([
    ["tool", "find_assets", "done", "3"],
    ["tool", "find_assets", "warning", null],
    ["tool", "tag", "failed", null],
    ["result", "Beach", "done", "3"],
    ["approval", "Confirm", "committed", null],
    ["answer", "Answer", "done", null],
  ]);
  expect(trace[1]!.body).toBe("No matching assets");
  expect(trace[2]!.params).toEqual([{ key: "hint", value: "retry" }]);
  // The approval step routes a decision by its interrupt id and shows the receipt.
  expect(trace[4]!.id).toBe("int1");
  expect(trace[4]!.body).toBe("Added 3");
  expect(trace[4]!.approval).toEqual({ title: "Add 3?", detail: "", confirmLabel: "Confirm" });
});

test("a stopped turn's answer reads stopped, and a failure is its own answer step", () => {
  const trace = islandTrace(turn({ text: "Partial", status: "stopped", error: "Lost the connection" }), copy);
  expect(trace.map((block) => [block.kind, block.status, block.body])).toEqual([
    ["answer", "stopped", "Partial"],
    ["answer", "failed", "Lost the connection"],
  ]);
});

test("the approval state follows the confirmation and its receipt", () => {
  const interrupt = { id: "int1", info: { effect_id: "ef1" } };
  expect(approvalState(turn({}))).toBe(null);
  expect(approvalState(turn({ status: "awaiting", confirm: { interrupt, state: "pending" } }))).toBe("pending");
  expect(approvalState(turn({ status: "stopped", confirm: { interrupt, state: "pending" } }))).toBe("cancelled");
  expect(approvalState(turn({ status: "running", confirm: { interrupt, state: "submitting", approved: false } }))).toBe("submitting_rejection");
  const rejected = { effect_id: "ef1", tool_name: "album_add", status: "rejected" as const, count: 0, message: "Nothing added" };
  expect(approvalState(turn({ confirm: { interrupt, state: "done", approved: true }, receipts: [rejected] }))).toBe("rejected");
  expect(approvalState(turn({ confirm: { interrupt, state: "done", approved: true } }))).toBe("committed");
});

test("the panel row is a tool's summary, and the running pill names the current step", () => {
  const running = { executionId: "a", name: "find_assets", status: "running" as const };
  expect(panelStep(running, copy)).toEqual({ id: "tool:a", kind: "tool", label: "Working on it.", meta: undefined, status: "running", body: "", params: undefined });
  const current = turn({ status: "running", tools: [running] });
  expect(runningStep(islandTrace(current, copy), current, copy)?.label).toBe("Working on it.");
  expect(runningStep([], current, copy)).toBe(null);
});
