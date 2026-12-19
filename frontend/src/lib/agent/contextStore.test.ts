import { expect, test } from "nsh/test";
import { activeContext, clearExclusions, exclude, offer, register, resetSession, snapshotForSend, unregister } from "./contextStore";

test("contributors coexist, exclusion is local to one send, and session reset forgets both", () => {
  resetSession();
  const selection = { id: "gallery-selection", type: "selection" as const, label: "2 selected", assetIds: ["a", "b"] };
  const viewing = { id: "carousel-viewing", type: "viewing" as const, label: "Viewing asset", assetIds: ["c"] };
  register(selection);
  register(viewing);
  const first = snapshotForSend();
  exclude(selection.id);
  register({ ...viewing, assetIds: ["d"] });
  expect(snapshotForSend()).toEqual([{ label: viewing.label, type: viewing.type, asset_ids: ["d"] }]);
  expect(first[1]!.asset_ids).toEqual(["c"]);
  clearExclusions();
  expect(snapshotForSend().length).toBe(2);
  exclude(selection.id);
  unregister(selection.id);
  register(selection);
  expect(snapshotForSend().length).toBe(2);
  resetSession();
  expect(snapshotForSend()).toEqual([]);
});

// web/'s contributor effects unregister before every change, so a dropped
// chip returns for another photo or another selection, and only then.
test("a dropped chip stays dropped for the same contribution and returns for a changed one", () => {
  resetSession();
  const viewing = { type: "viewing" as const, label: "Viewing asset", assetIds: ["a"] };
  offer("carousel-viewing", viewing);
  offer("gallery-selection", { type: "selection", label: "1 selected", assetIds: ["s"] });
  exclude("carousel-viewing");
  // The same photo again (a re-run with nothing changed) keeps the drop.
  offer("carousel-viewing", { ...viewing, assetIds: ["a"] });
  expect(snapshotForSend()).toEqual([{ type: "selection", label: "1 selected", asset_ids: ["s"] }]);
  // The next photo is new context: offered again, after the selection.
  offer("carousel-viewing", { ...viewing, assetIds: ["b"] });
  expect(activeContext().map((item) => item.id)).toEqual(["gallery-selection", "carousel-viewing"]);
  expect(snapshotForSend()[1]).toEqual({ type: "viewing", label: "Viewing asset", asset_ids: ["b"] });
  // Nothing to offer (selection cleared, viewer closing) removes the chip.
  offer("gallery-selection", { type: "selection", label: "0 selected", assetIds: [] });
  offer("carousel-viewing", null);
  expect(activeContext()).toEqual([]);
  resetSession();
});
